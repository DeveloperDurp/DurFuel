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

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/store"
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
	_, err = f.pool.CreateUser(ctx, store.User{ID: uuid.New(), Email: email.String(), PasswordHash: passwordHash.String()})
	require.NoError(t, err)
	repositories := f.pool.AuthRepositories()
	loaded, err := repositories.Users.GetByEmail(ctx, email)
	require.NoError(t, err)
	require.True(t, hasher.Verify(loaded.PasswordHash, passwordText))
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
	_, err = f.pool.Pool().Exec(ctx, "INSERT INTO sessions (id,user_id,session_token_hash,expires_at) VALUES ($1,$2,$3,$4)", uuid.New(), f.owner, sessionDigest[:], now.Add(time.Hour))
	require.NoError(t, err)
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
	oldSecret := "old-session-secret"
	oldDigest := sha256.Sum256([]byte(oldSecret))
	created, err := f.pool.CreateSession(ctx, store.Session{ID: uuid.New(), UserID: f.owner, Hash: oldDigest[:], ExpiresAt: now.Add(time.Hour)})
	require.NoError(t, err)
	now = created.CreatedAt.Add(time.Second)

	// When
	var group sync.WaitGroup
	errs := make(chan error, 2)
	group.Add(2)
	for range 2 {
		go func() {
			defer group.Done()
			_, rotateErr := f.pool.AuthRepositories().Sessions.Rotate(ctx, oldDigest, sha256.Sum256([]byte(uuid.NewString())), now)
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
	require.NoError(t, f.pool.AuthRepositories().Sessions.Put(ctx, auth.SessionRecord{Digest: logoutDigest, Principal: auth.Principal{UserID: auth.UserID(f.owner.String())}, ExpiresAt: now.Add(time.Hour)}))
	logoutAt := time.Now().UTC().Add(time.Second)
	require.NoError(t, f.pool.AuthRepositories().Sessions.Revoke(ctx, logoutDigest, logoutAt))
	_, err = f.pool.AuthRepositories().Sessions.Get(ctx, logoutDigest, logoutAt)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
}
