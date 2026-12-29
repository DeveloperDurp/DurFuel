package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/api"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

func TestParseBearer_rejects_malformed_headers_and_cookies(t *testing.T) {
	// Given
	cases := []string{"", "Basic abc", "Bearer", "Bearer a b", "bearer secret"}
	for _, value := range cases {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		request.Header.Set("Authorization", value)
		// When
		_, err := parseBearer(request)
		// Then
		if !errors.Is(err, ErrInvalidBearer) {
			t.Errorf("authorization %q error = %v", value, err)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	request.AddCookie(&http.Cookie{Name: "session", Value: "secret"})
	_, err := parseBearer(request)
	if !errors.Is(err, ErrInvalidBearer) {
		t.Fatalf("cookie authentication error = %v", err)
	}
}

func TestWriteProblem_maps_security_conflicts_and_hides_internal_errors(t *testing.T) {
	// Given
	cases := map[string]error{
		"conflict":      security.ErrIdempotencyInFlight,
		"unprocessable": security.ErrIdempotencyPayloadMismatch,
		"missing":       auth.ErrForbidden, "internal": errors.New("secret stack: store: not found"),
	}
	codes := map[string]int{
		"conflict": http.StatusConflict, "unprocessable": http.StatusUnprocessableEntity, "missing": http.StatusNotFound, "internal": http.StatusInternalServerError,
	}
	for name, testCase := range cases {
		writer := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/vehicles", nil)
		// When
		WriteProblem(writer, request, testCase)
		// Then
		if writer.Code != codes[name] || writer.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s response = %d %q", name, writer.Code, writer.Header().Get("Content-Type"))
		}
		if strings.Contains(writer.Body.String(), "secret") || strings.Contains(writer.Body.String(), "stack") {
			t.Errorf("%s leaked internal detail: %s", name, writer.Body.String())
		}
		var problem Problem
		if err := json.Unmarshal(writer.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if name == "conflict" && (problem.Type != security.ProblemTypeIdempotencyInFlight || problem.Code != security.ProblemCodeIdempotencyInFlight) {
			t.Errorf("conflict problem = %#v", problem)
		}
		if name == "unprocessable" && (problem.Type != security.ProblemTypeIdempotencyPayloadMismatch || problem.Code != security.ProblemCodeIdempotencyPayloadMismatch) {
			t.Errorf("unprocessable problem = %#v", problem)
		}
	}
}

func TestMiddleware_recovers_panic_and_assigns_request_trace_ids(t *testing.T) {
	// Given
	handler := RequestContext(Recovery(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("secret stack")
	})))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	// When
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	// Then
	if response.Code != http.StatusInternalServerError || response.Header().Get("X-Request-ID") == "" || response.Header().Get("Trace-Id") == "" {
		t.Fatalf("panic response = %d headers = %#v", response.Code, response.Header())
	}
	if strings.Contains(response.Body.String(), "secret") || strings.Contains(response.Body.String(), "stack") {
		t.Fatalf("panic response leaked detail: %s", response.Body.String())
	}
}

func TestMapError_maps_owner_and_precondition_errors(t *testing.T) {
	// Given / When / Then
	if got := MapError(auth.ErrForbidden); got.Status != http.StatusNotFound {
		t.Fatalf("forbidden status = %d", got.Status)
	}
	if got := MapError(security.ErrETagMismatch); got.Status != http.StatusPreconditionFailed {
		t.Fatalf("etag status = %d", got.Status)
	}
	if got := MapError(context.DeadlineExceeded); got.Status != http.StatusGatewayTimeout {
		t.Fatalf("deadline status = %d", got.Status)
	}
}

func TestTimeout_writes_rfc9457_gateway_timeout(t *testing.T) {
	// Given
	handler := RequestContext(Timeout(time.Millisecond, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
		WriteProblem(writer, request, request.Context().Err())
	})))
	// When
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
	// Then
	if response.Code != http.StatusGatewayTimeout || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("timeout response = %d %q", response.Code, response.Header().Get("Content-Type"))
	}
}

func TestJSONContentType_rejects_unsupported_media_as_problem(t *testing.T) {
	// Given
	request := httptest.NewRequest(http.MethodPost, "/api/v1/vehicles", strings.NewReader("x"))
	request.Header.Set("Content-Type", "text/plain")
	// When
	response := httptest.NewRecorder()
	JSONContentType(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(response, request)
	// Then
	if response.Code != http.StatusBadRequest || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("unsupported media response = %d %q", response.Code, response.Header().Get("Content-Type"))
	}
}

func TestHandler_mounts_generated_api_and_maps_openapi_body_errors(t *testing.T) {
	// Given
	document, err := api.Contract()
	if err != nil {
		t.Fatal(err)
	}
	patService := security.PATService{}
	handler, err := Handler(NewServer(), Options{Document: document, PAT: &patService})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/vehicles", bytes.NewBufferString(`{"name":"x"}`))
	request.Host = "api.example.com"
	request.URL.Scheme = "https"
	request.URL.Host = request.Host
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer malformed")
	request.Header.Set("Idempotency-Key", "valid")
	// When
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	// Then
	if response.Code != http.StatusUnprocessableEntity || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("mounted validation response = %d %q body=%s", response.Code, response.Header().Get("Content-Type"), response.Body.String())
	}
	var problem Problem
	if err = json.Unmarshal(response.Body.Bytes(), &problem); err != nil || problem.Status != response.Code {
		t.Fatalf("problem = %#v, %v", problem, err)
	}
}
