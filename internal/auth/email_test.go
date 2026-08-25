package auth_test

import (
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestEmail_Normalize_trims_and_lowercases(t *testing.T) {
	// Given
	raw := "  Alice@Example.COM "

	// When
	email, err := auth.NewEmail(raw)
	// Then
	if err != nil {
		t.Fatalf("normalize email: %v", err)
	}
	if got := email.String(); got != "alice@example.com" {
		t.Fatalf("normalized email = %q", got)
	}
}

func TestEmail_Normalize_rejects_malformed_input(t *testing.T) {
	// Given
	inputs := []string{"", "not-an-email", "Alice <alice@example.com>"}

	for _, input := range inputs {
		// When
		_, err := auth.NewEmail(input)

		// Then
		if err == nil {
			t.Fatalf("NewEmail(%q) accepted malformed input", input)
		}
	}
}
