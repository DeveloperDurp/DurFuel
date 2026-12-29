package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestAuthStore_persists_only_digests_and_consumes_tokens_once(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	email, err := auth.NewEmail("db-auth@example.com")
	require.NoError(t, err)
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	passwordText := "correct horse battery staple"
	passwordHash, err := hasher.Hash(passwordText)
	require.NoError(t, err)
	repositories := f.pool.AccountRepositories()
	user := account.User{ID: auth.UserID(uuid.NewString()), Email: email, Password: passwordHash}
	require.NoError(t, repositories.Users.CreateWithVerification(ctx, user, auth.TokenRecord{Digest: sha256.Sum256([]byte("initial")), Kind: auth.TokenEmailVerification, Subject: string(user.ID), ExpiresAt: now.Add(time.Hour)}))
	byID, err := repositories.Users.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, email, byID.Email)
	loaded, err := repositories.Users.GetByEmail(ctx, email)
	require.NoError(t, err)
	require.True(t, hasher.Verify(loaded.Password, passwordText))
	secret := "verification-secret"
	digest := sha256.Sum256([]byte(secret))
	record := auth.TokenRecord{Digest: digest, Kind: auth.TokenEmailVerification, Subject: f.owner.String(), ExpiresAt: now.Add(time.Hour)}

	// When
	require.NoError(t, repositories.Tokens.Put(ctx, record))
	consumeAt := time.Now().UTC().Add(time.Second)
	consumed, err := repositories.Tokens.Take(ctx, digest, consumeAt)

	// Then
	require.NoError(t, err)
	require.Equal(t, record.Subject, consumed.Subject)
	var storedPassword, storedSession, storedToken string
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT password_hash FROM users WHERE email = $1", email.String()).Scan(&storedPassword))
	sessionSecret := "session-secret"
	sessionDigest := sha256.Sum256([]byte(sessionSecret))
	require.NoError(t, repositories.Sessions.Put(ctx, auth.SessionRecord{
		Digest: sessionDigest, Principal: auth.Principal{UserID: auth.UserID(f.owner.String())}, ExpiresAt: now.Add(time.Hour),
	}))
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT encode(session_token_hash,'hex') FROM sessions WHERE user_id = $1", f.owner).Scan(&storedSession))
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT encode(token_hash,'hex') FROM verification_tokens WHERE user_id = $1", f.owner).Scan(&storedToken))
	require.NotEqual(t, passwordText, storedPassword)
	require.NotEqual(t, hex.EncodeToString([]byte(sessionSecret)), storedSession)
	require.NotEqual(t, hex.EncodeToString([]byte(secret)), storedToken)
	_, err = repositories.Tokens.Take(ctx, digest, consumeAt)
	require.ErrorIs(t, err, auth.ErrTokenUnavailable)
	expiredDigest := sha256.Sum256([]byte("expired-token"))
	require.NoError(t, repositories.Tokens.Put(ctx, auth.TokenRecord{Digest: expiredDigest, Kind: auth.TokenPasswordReset, Subject: f.owner.String(), ExpiresAt: consumeAt.Add(-time.Second)}))
	_, err = repositories.Tokens.Take(ctx, expiredDigest, consumeAt)
	require.ErrorIs(t, err, auth.ErrTokenUnavailable)
	revokedDigest := sha256.Sum256([]byte("revoked-token"))
	require.NoError(t, repositories.Tokens.Put(ctx, auth.TokenRecord{Digest: revokedDigest, Kind: auth.TokenPasswordReset, Subject: f.owner.String(), ExpiresAt: consumeAt.Add(time.Hour)}))
	require.NoError(t, repositories.Tokens.Revoke(ctx, revokedDigest, consumeAt))
	_, err = repositories.Tokens.Take(ctx, revokedDigest, consumeAt)
	require.ErrorIs(t, err, auth.ErrTokenUnavailable)
}

func TestAuthStore_session_rotation_is_atomic_under_concurrency(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	sessions := f.pool.AccountRepositories().Sessions
	oldSecret := "old-session-secret"
	oldDigest := sha256.Sum256([]byte(oldSecret))
	owner := auth.UserID(f.owner.String())
	require.NoError(t, sessions.Put(ctx, auth.SessionRecord{
		Digest: oldDigest, Principal: auth.Principal{UserID: owner}, ExpiresAt: now.Add(time.Hour),
	}))
	now = time.Now().UTC().Add(time.Second)
	active, err := sessions.Get(ctx, oldDigest, now)
	require.NoError(t, err)
	require.Equal(t, owner, active.Principal.UserID)
	foreign, err := sessions.List(ctx, auth.UserID(f.other.String()), now)
	require.NoError(t, err)
	require.Empty(t, foreign)

	// When
	var group sync.WaitGroup
	errs := make(chan error, 2)
	group.Add(2)
	for range 2 {
		go func() {
			defer group.Done()
			_, rotateErr := sessions.Rotate(ctx, oldDigest, sha256.Sum256([]byte(uuid.NewString())), now)
			errs <- rotateErr
		}()
	}
	group.Wait()
	close(errs)

	// Then
	var success, failure int
	for rotateErr := range errs {
		if rotateErr == nil {
			success++
			continue
		}
		if errors.Is(rotateErr, auth.ErrSessionUnavailable) {
			failure++
			continue
		}
		t.Fatalf("unexpected rotation error: %v", rotateErr)
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, failure)
	logoutDigest := sha256.Sum256([]byte("logout-session"))
	require.NoError(t, sessions.Put(ctx, auth.SessionRecord{Digest: logoutDigest, Principal: auth.Principal{UserID: auth.UserID(f.owner.String())}, ExpiresAt: now.Add(time.Hour)}))
	logoutAt := time.Now().UTC().Add(time.Second)
	require.NoError(t, sessions.Revoke(ctx, logoutDigest, logoutAt))
	_, err = sessions.Get(ctx, logoutDigest, logoutAt)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
}
