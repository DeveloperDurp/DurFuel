package auth_test

import (
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestPasswordHasher_hashes_verifies_and_detects_upgrade(t *testing.T) {
	// Given
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 19 * 1024, Iterations: 2, Parallelism: 1})

	// When
	hash, err := hasher.Hash("correct horse battery staple")
	// Then
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if hash.String() == "correct horse battery staple" {
		t.Fatal("password hash stored plaintext")
	}
	if !hasher.Verify(hash, "correct horse battery staple") {
		t.Fatal("correct password did not verify")
	}
	if hasher.Verify(hash, "wrong password") {
		t.Fatal("wrong password verified")
	}
	if hasher.NeedsUpgrade(hash) {
		t.Fatal("current hash needs upgrade")
	}
}

func TestPasswordHasher_detects_old_parameters(t *testing.T) {
	// Given
	old := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	current := auth.NewPasswordHasher(auth.DefaultPasswordParameters())
	hash, err := old.Hash("password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	// When / Then
	if !current.NeedsUpgrade(hash) {
		t.Fatal("old password parameters were not detected")
	}
}
