package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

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

func TestScopeFor_accepts_every_contract_scope(t *testing.T) {
	// Given
	cases := []struct {
		name  string
		scope security.Scope
	}{
		{"vehicles read", security.ScopeVehiclesRead},
		{"vehicles write", security.ScopeVehiclesWrite},
		{"fuel entries read", security.ScopeFuelEntriesRead},
		{"fuel entries write", security.ScopeFuelEntriesWrite},
		{"stats read", security.ScopeStatsRead},
		{"exports read", security.ScopeExportsRead},
	}
	for _, testCase := range cases {
		// When
		got, err := scopeFor(testCase.scope)
		// Then
		if err != nil || got != testCase.scope {
			t.Errorf("%s scope = %q, %v", testCase.name, got, err)
		}
	}
}

func TestWriteProblem_maps_security_conflicts_and_hides_internal_errors(t *testing.T) {
	// Given
	cases := map[string]error{
		"conflict":      security.ErrIdempotencyInFlight,
		"unprocessable": security.ErrIdempotencyPayloadMismatch,
		"missing":       auth.ErrForbidden,
	}
	codes := map[string]int{
		"conflict": http.StatusConflict, "unprocessable": http.StatusUnprocessableEntity, "missing": http.StatusNotFound,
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

func TestCursorCodec_rejects_tampering_and_expiry(t *testing.T) {
	// Given
	codec := NewCursorCodec([]byte("01234567890123456789012345678901"), time.Unix(100, 0).UTC(), time.Minute)
	cursor, err := codec.Encode(Cursor{Key: "row-1", Version: 7})
	if err != nil {
		t.Fatal(err)
	}
	// When
	decoded, err := codec.Decode(cursor)
	// Then
	if err != nil || decoded.Key != "row-1" || decoded.Version != 7 {
		t.Fatalf("decoded cursor = %#v, %v", decoded, err)
	}
	mutated := cursor[:len(cursor)-1] + "x"
	if _, err = codec.Decode(mutated); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("tampered cursor error = %v", err)
	}
	expired := NewCursorCodec(codec.key[:], time.Unix(200, 0).UTC(), time.Minute)
	if _, err = expired.Decode(cursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("expired cursor error = %v", err)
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

func TestDecimal_rejects_values_outside_the_openapi_schema(t *testing.T) {
	// Given
	values := []string{"+1", "01", "1.12345", "12345678901234"}
	for _, value := range values {
		// When
		_, err := Decimal(value)
		// Then
		if err == nil {
			t.Errorf("decimal %q was accepted outside the contract", value)
		}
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
	documentBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := openapi3.NewLoader().LoadFromData(documentBytes)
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
	// When
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	// Then
	if (response.Code != http.StatusBadRequest && response.Code != http.StatusUnprocessableEntity) || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("mounted validation response = %d %q body=%s", response.Code, response.Header().Get("Content-Type"), response.Body.String())
	}
	var problem Problem
	if err = json.Unmarshal(response.Body.Bytes(), &problem); err != nil || problem.Status != response.Code {
		t.Fatalf("problem = %#v, %v", problem, err)
	}
}
