// Package security contains persistence seams for API security primitives.
package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const tokenPrefix = "ft_pat_"

// Scope is an authorization capability granted to a PAT.
type Scope string

// PAT scopes are deliberately finite and operation-specific.
const (
	ScopeVehiclesRead     Scope = "vehicles:read"
	ScopeVehiclesWrite    Scope = "vehicles:write"
	ScopeFuelEntriesRead  Scope = "fuel_entries:read"
	ScopeFuelEntriesWrite Scope = "fuel_entries:write"
	ScopeStatsRead        Scope = "stats:read"
	ScopeExportsRead      Scope = "exports:read"
)

var validScopes = map[Scope]struct{}{
	ScopeVehiclesRead: {}, ScopeVehiclesWrite: {}, ScopeFuelEntriesRead: {},
	ScopeFuelEntriesWrite: {}, ScopeStatsRead: {}, ScopeExportsRead: {},
}

// PAT verification errors are intentionally generic at the HTTP boundary.
var (
	ErrInvalidPAT  = errors.New("invalid personal access token")
	ErrPATExpired  = errors.New("personal access token expired")
	ErrPATRevoked  = errors.New("personal access token revoked")
	ErrPATScope    = errors.New("personal access token scope denied")
	ErrPATIssue    = errors.New("invalid personal access token request")
	ErrPATRevealed = errors.New("personal access token already revealed")
)

// PATRecord is the hash-only persisted representation of a PAT.
//
//nolint:govet // field order follows the persistence contract.
type PATRecord struct {
	ExpiresAt  time.Time
	RevokedAt  time.Time
	LastUsedAt time.Time
	Scopes     []Scope
	ID         string
	Principal  string
	Name       string
	TokenHash  string
}

// PATIssue contains validated PAT issuance inputs.
//
//nolint:govet // field order follows the issuance contract.
type PATIssue struct {
	ExpiresAt time.Time
	Scopes    []Scope
	Principal string
	Name      string
}

// IssuedPAT holds a one-time reveal handle and persisted record.
//
//nolint:govet // the public record precedes its private reveal state.
type IssuedPAT struct {
	Record PATRecord
	state  *patReveal
}

type patReveal struct {
	secret   string
	revealed bool
	mu       sync.Mutex
}

// PATStore is the T7 persistence seam for PAT rows and scope updates.
type PATStore interface {
	CreatePAT(context.Context, PATRecord) error
	FindPATByHash(context.Context, string) (PATRecord, error)
	TouchPAT(context.Context, string, time.Time) error
	RevokePAT(context.Context, string, time.Time) error
}

// PATService issues, verifies, and revokes scoped PATs.
type PATService struct {
	store       PATStore
	clock       Clock
	lastUseWait time.Duration
}

// NewPATService constructs a PAT service with a one-minute last-used throttle.
func NewPATService(store PATStore, clock Clock) PATService {
	return PATService{store: store, clock: clock, lastUseWait: time.Minute}
}

// Issue creates a hash-only PAT and returns a one-time reveal handle.
func (s PATService) Issue(ctx context.Context, input PATIssue) (IssuedPAT, error) {
	if input.Principal == "" || input.Name == "" || len(input.Scopes) == 0 || len(input.Scopes) > len(validScopes) {
		return IssuedPAT{}, ErrPATIssue
	}
	seen := make(map[Scope]struct{}, len(input.Scopes))
	for _, scope := range input.Scopes {
		if _, ok := validScopes[scope]; !ok {
			return IssuedPAT{}, ErrPATIssue
		}
		if _, duplicate := seen[scope]; duplicate {
			return IssuedPAT{}, ErrPATIssue
		}
		seen[scope] = struct{}{}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return IssuedPAT{}, fmt.Errorf("generate PAT secret: %w", err)
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return IssuedPAT{}, fmt.Errorf("generate PAT ID: %w", err)
	}
	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256(secret)
	record := PATRecord{
		ID: uuid.UUID(idBytes).String(), Principal: input.Principal,
		Name:      input.Name,
		TokenHash: hex.EncodeToString(hash[:]),
		Scopes:    append([]Scope(nil), input.Scopes...), ExpiresAt: input.ExpiresAt,
	}
	if err := s.store.CreatePAT(ctx, record); err != nil {
		return IssuedPAT{}, fmt.Errorf("persist PAT: %w", err)
	}
	return IssuedPAT{Record: record, state: &patReveal{secret: token}}, nil
}

// Reveal returns the raw PAT exactly once.
func (issued *IssuedPAT) Reveal() (string, error) {
	issued.state.mu.Lock()
	defer issued.state.mu.Unlock()
	if issued.state.revealed {
		return "", ErrPATRevealed
	}
	issued.state.revealed = true
	return issued.state.secret, nil
}

// Verify authenticates a PAT without using the raw token as a lookup value.
func (s PATService) Verify(ctx context.Context, token string, required Scope) (PATRecord, error) {
	secret, err := parsePATSecret(token)
	if err != nil {
		return PATRecord{}, ErrInvalidPAT
	}
	hash := sha256.Sum256(secret)
	record, err := s.store.FindPATByHash(ctx, hex.EncodeToString(hash[:]))
	if err != nil {
		return PATRecord{}, ErrInvalidPAT
	}
	want := make([]byte, sha256.Size)
	decodedHash, decodeErr := hex.DecodeString(record.TokenHash)
	if decodeErr == nil && len(decodedHash) == len(want) {
		copy(want, decodedHash)
	}
	if subtle.ConstantTimeCompare(hash[:], want) != 1 {
		return PATRecord{}, ErrInvalidPAT
	}
	now := s.clock.Now()
	if accessErr := validatePATAccess(record, required, now); accessErr != nil {
		return PATRecord{}, accessErr
	}
	if record.LastUsedAt.IsZero() || !now.Before(record.LastUsedAt.Add(s.lastUseWait)) {
		if touchErr := s.store.TouchPAT(ctx, record.ID, now); touchErr != nil {
			return PATRecord{}, fmt.Errorf("touch PAT: %w", touchErr)
		}
	}
	return record, nil
}

func parsePATSecret(token string) ([]byte, error) {
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 128 || len(token) <= len(tokenPrefix) {
		return nil, ErrInvalidPAT
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, tokenPrefix))
	if err != nil || len(secret) != 32 {
		return nil, ErrInvalidPAT
	}
	return secret, nil
}

func validatePATAccess(record PATRecord, required Scope, now time.Time) error {
	if !record.RevokedAt.IsZero() {
		return ErrPATRevoked
	}
	if !record.ExpiresAt.IsZero() && !now.Before(record.ExpiresAt) {
		return ErrPATExpired
	}
	if _, ok := validScopes[required]; !ok || !hasScope(record.Scopes, required) {
		return ErrPATScope
	}
	return nil
}

// Revoke marks a PAT unusable through the persistence seam.
func (s PATService) Revoke(ctx context.Context, id string) error {
	if id == "" {
		return ErrPATIssue
	}
	return s.store.RevokePAT(ctx, id, s.clock.Now())
}

func hasScope(scopes []Scope, required Scope) bool {
	for _, scope := range scopes {
		if scope == required {
			return true
		}
	}
	return false
}

// Clock supplies time without coupling security logic to wall-clock calls.
type Clock interface{ Now() time.Time }
