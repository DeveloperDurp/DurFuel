package auth_test

import (
	"context"
	"errors"
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestAuthorization_requires_principal_and_matching_owner(t *testing.T) {
	// Given
	principal := auth.Principal{UserID: "owner-1"}

	// When / Then
	if err := auth.RequireOwner(principal, auth.OwnerID("owner-1")); err != nil {
		t.Fatalf("matching owner rejected: %v", err)
	}
	if err := auth.RequireOwner(auth.Principal{}, auth.OwnerID("owner-1")); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("empty principal error = %v", err)
	}
	if err := auth.RequireOwner(principal, auth.OwnerID("owner-2")); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("foreign owner error = %v", err)
	}
}

func TestPrincipalContext_round_trips_authenticated_identity(t *testing.T) {
	// Given
	principal := auth.Principal{UserID: "owner-1"}

	// When
	got, err := auth.PrincipalFromContext(auth.WithPrincipal(context.Background(), principal))

	// Then
	if err != nil || got != principal {
		t.Fatalf("principal context = %#v, %v", got, err)
	}
}
