package auth_test

import (
	"net/http"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestSessionCookie_sets_environment_security_attributes(t *testing.T) {
	// Given
	expires := time.Unix(200, 0).UTC()

	// When
	production := auth.NewSessionCookie("secret", expires, true)
	development := auth.NewSessionCookie("secret", expires, false)

	// Then
	if !production.Secure || !production.HttpOnly || production.SameSite != http.SameSiteLaxMode || production.Path != "/" {
		t.Fatalf("production cookie attributes = %#v", production)
	}
	if development.Secure {
		t.Fatal("development cookie requires HTTPS")
	}
}
