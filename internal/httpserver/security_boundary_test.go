package httpserver

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
)

func TestServer_security_boundary_rejects_spoofed_authority_and_unsafe_mutations(t *testing.T) {
	// Given
	configuration := testConfig()
	configuration.TrustedHost = "app.example.test"
	configuration.TrustedOrigin = "https://app.example.test"
	configuration.MaxBodyBytes = 32
	configuration.Production = true
	server := New(configuration, Dependencies{
		Clock: clock.System{}, IDs: fixedIDs{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusNoContent) }))

	tests := []struct {
		request    *http.Request
		name       string
		wantStatus int
	}{
		{
			name:       "rejects untrusted host",
			request:    httptest.NewRequest(http.MethodGet, "https://evil.example.test/", nil),
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "rejects cross origin mutation",
			request: func() *http.Request {
				request := httptest.NewRequest(http.MethodPost, "https://app.example.test/login", strings.NewReader("x=1"))
				request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				request.Header.Set("Origin", "https://evil.example.test")
				return request
			}(),
			wantStatus: http.StatusForbidden,
		},
		{
			name: "rejects unsupported mutation content type",
			request: func() *http.Request {
				request := httptest.NewRequest(http.MethodPost, "https://app.example.test/login", strings.NewReader(`{"x":1}`))
				request.Header.Set("Content-Type", "application/json")
				return request
			}(),
			wantStatus: http.StatusUnsupportedMediaType,
		},
		{
			name: "rejects declared oversized body",
			request: func() *http.Request {
				request := httptest.NewRequest(http.MethodPost, "https://app.example.test/login", strings.NewReader(strings.Repeat("x", 33)))
				request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				return request
			}(),
			wantStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name: "does not trust forwarded origin spoofing",
			request: func() *http.Request {
				request := httptest.NewRequest(http.MethodGet, "https://app.example.test/", nil)
				request.Header.Set("X-Forwarded-Host", "evil.example.test")
				request.Header.Set("X-Forwarded-Proto", "http")
				return request
			}(),
			wantStatus: http.StatusNoContent,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// When
			response := httptest.NewRecorder()
			server.Handler().ServeHTTP(response, test.request)

			// Then
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if response.Header().Get("Content-Security-Policy") == "" ||
				response.Header().Get("Strict-Transport-Security") == "" ||
				response.Header().Get("X-Frame-Options") != "DENY" ||
				response.Header().Get("X-Content-Type-Options") != "nosniff" ||
				response.Header().Get("Referrer-Policy") == "" ||
				response.Header().Get("Permissions-Policy") == "" {
				t.Fatalf("security headers missing: %#v", response.Header())
			}
		})
	}
}
