package auth

import (
	"context"
	"crypto/subtle"
	"errors"
)

var (
	// ErrUnauthenticated identifies a missing principal.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden identifies an owner mismatch.
	ErrForbidden = errors.New("forbidden")
)

type (
	// UserID identifies an authenticated user.
	UserID string
	// OwnerID identifies the owner of a private resource.
	OwnerID string
)

// Principal is the authenticated identity carried by a request.
type Principal struct{ UserID UserID }

// RequireOwner enforces authentication and owner-scoped access.
func RequireOwner(principal Principal, owner OwnerID) error {
	if principal.UserID == "" {
		return ErrUnauthenticated
	}
	if UserID(owner) != principal.UserID {
		return ErrForbidden
	}
	return nil
}

type principalContextKey struct{}

// WithPrincipal attaches an authenticated principal to a context.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

// PrincipalFromContext returns the authenticated principal from a context.
func PrincipalFromContext(ctx context.Context) (Principal, error) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	if !ok || principal.UserID == "" {
		return Principal{}, ErrUnauthenticated
	}
	return principal, nil
}

// ConstantTimeEqual compares equal-length secret values without early exit.
func ConstantTimeEqual(left, right []byte) bool {
	return subtle.ConstantTimeCompare(left, right) == 1
}
