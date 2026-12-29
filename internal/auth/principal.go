// Package auth contains credential, session, token, and authorization primitives.
package auth

import (
	"context"
	"errors"
)

var (
	// ErrUserNotFound identifies an absent user record.
	ErrUserNotFound = errors.New("user not found")
	// ErrUnauthenticated identifies a missing principal.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden identifies an owner mismatch.
	ErrForbidden = errors.New("forbidden")
)

// UserID identifies an authenticated user.
type UserID string

// Principal is the authenticated identity carried by a request.
type Principal struct{ UserID UserID }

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
