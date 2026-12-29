package auth_test

import (
	"context"
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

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
