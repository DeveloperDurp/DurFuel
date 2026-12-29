package config

import (
	"os"
	"strings"
	"testing"
)

func Test_Load_returns_validated_configuration_when_environment_valid(t *testing.T) {
	// Given
	setValidEnvironment(t)

	// When
	configuration, err := Load()
	// Then
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.SMTPFrom != "sender@example.com" {
		t.Error("sender must be independent of SMTP credentials")
	}
	if configuration.Server.Address != "127.0.0.1:18080" {
		t.Errorf("Server.Address = %q, want %q", configuration.Server.Address, "127.0.0.1:18080")
	}
}

func Test_Load_applies_HTTP_timeouts_when_environment_valid(t *testing.T) {
	// Given
	setValidEnvironment(t)

	// When
	configuration, err := Load()
	// Then
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.Server.ReadHeaderTimeout.String() != "5s" ||
		configuration.Server.ReadTimeout.String() != "11s" ||
		configuration.Server.WriteTimeout.String() != "30s" ||
		configuration.Server.IdleTimeout.String() != "1m0s" ||
		configuration.Server.ShutdownTimeout.String() != "20s" {
		t.Errorf("Server timeouts = %+v, want configured timeout values", configuration.Server)
	}
}

func Test_Load_returns_field_error_when_required_setting_missing(t *testing.T) {
	settings := []string{
		"DATABASE_URL",
		"APP_BASE_URL",
		"SMTP_URL",
	}

	for _, setting := range settings {
		t.Run(setting, func(t *testing.T) {
			// Given
			setValidEnvironment(t)
			if err := os.Unsetenv(setting); err != nil {
				t.Fatal(err)
			}

			// When
			_, err := Load()

			// Then
			if err == nil {
				t.Fatal("Load() error = nil, want field validation error")
			}
			if !strings.Contains(err.Error(), setting) {
				t.Errorf("Load() error = %q, want field name %q", err, setting)
			}
		})
	}
}

func Test_Load_returns_field_error_when_setting_malformed(t *testing.T) {
	tests := []struct {
		name    string
		setting string
		value   string
	}{
		{name: "database URL", setting: "DATABASE_URL", value: "http://database.example"},
		{name: "base URL", setting: "APP_BASE_URL", value: "ftp://app.example"},
		{name: "implicit TLS unsupported", setting: "SMTP_URL", value: "smtps://mail.example:465"},
		{name: "invalid sender", setting: "SMTP_FROM", value: "smtp-login"},
		{name: "header injection", setting: "SMTP_FROM", value: "a@example.com\r\nBcc: x@example.com"},
		{name: "SMTP URL", setting: "SMTP_URL", value: "https://mail.example"},
		{name: "read header timeout", setting: "HTTP_READ_HEADER_TIMEOUT", value: "not-a-duration"},
		{name: "read timeout", setting: "HTTP_READ_TIMEOUT", value: "not-a-duration"},
		{name: "write timeout", setting: "HTTP_WRITE_TIMEOUT", value: "not-a-duration"},
		{name: "idle timeout", setting: "HTTP_IDLE_TIMEOUT", value: "not-a-duration"},
		{name: "shutdown timeout", setting: "HTTP_SHUTDOWN_TIMEOUT", value: "not-a-duration"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Given
			setValidEnvironment(t)
			t.Setenv(test.setting, test.value)

			// When
			_, err := Load()

			// Then
			if err == nil {
				t.Fatal("Load() error = nil, want validation error")
			}
			if !strings.Contains(err.Error(), test.setting) {
				t.Errorf("Load() error = %q, want field name %q", err, test.setting)
			}
		})
	}
}

func setValidEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("HOST", "127.0.0.1")
	t.Setenv("PORT", "18080")
	t.Setenv("DATABASE_URL", "postgres://fueltracker:password@127.0.0.1:5432/fueltracker?sslmode=disable")
	t.Setenv("APP_BASE_URL", "http://127.0.0.1:18080")
	t.Setenv("SMTP_URL", "smtp://username@127.0.0.1:1025")
	t.Setenv("SMTP_FROM", "sender@example.com")
	t.Setenv("HTTP_READ_TIMEOUT", "11s")
}
