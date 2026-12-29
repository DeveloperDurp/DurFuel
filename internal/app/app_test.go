package app

import (
	"log/slog"
	"net/http/httptest"
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/config"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestConfiguredOriginControlsCookieSecurity(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/example")
	t.Setenv("SMTP_URL", "smtp://localhost:1025")
	for _, scheme := range []string{"https", "http"} {
		base := scheme + "://example.test"
		t.Setenv("APP_BASE_URL", base)
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		database := store.New(nil)
		idempotency := security.NewIdempotencyService(database, clock.System{})
		server, err := newServer(cfg, slog.New(slog.DiscardHandler), database, &idempotency)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, httptest.NewRequest("GET", base+"/login", nil))
		cookies := rec.Result().Cookies()
		if rec.Code != 200 || len(cookies) != 1 || cookies[0].Name != "csrf_token" || cookies[0].Secure != (scheme == "https") {
			t.Errorf("%s login returned incorrect cookie security, status %d", scheme, rec.Code)
		}
	}
}

func TestSMTPMailerUsesIndependentSenderAndValidPorts(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/example")
	t.Setenv("APP_BASE_URL", "https://example.test")
	t.Setenv("SMTP_FROM", "sender@example.test")
	for _, tc := range []struct {
		suffix string
		port   int
	}{{"", 25}, {":1", 1}, {":587", 587}, {":65535", 65535}, {":0", 0}, {":65536", 0}} {
		t.Setenv("SMTP_URL", "smtp://relay-user:fixture@relay.example.test"+tc.suffix)
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		got, err := smtpMailer(cfg)
		if tc.port == 0 {
			if err == nil {
				t.Errorf("accepted invalid SMTP port %s", tc.suffix)
			}
			continue
		}
		want := mail.NewSMTP(mail.SMTPConfig{
			Host: "relay.example.test", Port: tc.port, From: "sender@example.test",
			Username: "relay-user", Password: "fixture",
		})
		if err != nil || got != want {
			t.Errorf("unexpected SMTP configuration for port %d", tc.port)
		}
	}
}
