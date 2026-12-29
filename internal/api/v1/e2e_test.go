package v1

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	contractapi "gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type e2eStrictServer struct{ gen.StrictServerInterface }

func (server e2eStrictServer) GetVehicle(ctx context.Context, request gen.GetVehicleRequestObject) (gen.GetVehicleResponseObject, error) {
	if request.Id == "slow0000" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, store.ErrNotFound
}

func (server e2eStrictServer) ListVehicles(context.Context, gen.ListVehiclesRequestObject) (gen.ListVehiclesResponseObject, error) {
	return gen.ListVehicles200JSONResponse{VehiclePageJSONResponse: gen.VehiclePageJSONResponse(gen.VehiclePage{})}, nil
}

func TestMountedAPI_authenticated_status_matrix_and_request_log_correlation(t *testing.T) {
	// Given
	server, token, logs := newMountedE2EServer(t, nil, 100*time.Millisecond)
	for name, testCase := range mountedStatusCases() {
		t.Run(name, func(t *testing.T) {
			runMountedStatusCase(t, server, token, logs, testCase)
		})
	}
}

type mountedStatusCase struct {
	headers            map[string]string
	method, path, body string
	want               int
	unauthenticated    bool
}

func mountedStatusCases() map[string]mountedStatusCase {
	return map[string]mountedStatusCase{
		"unauthorized": {method: http.MethodGet, path: "/api/v1/me", want: http.StatusUnauthorized, unauthenticated: true},
		"unsupported media": {
			method: http.MethodPost, path: "/api/v1/vehicles", body: "x",
			headers: map[string]string{"Content-Type": "text/plain"}, want: http.StatusBadRequest,
		},
		"decimal validation": {
			method: http.MethodPost, path: "/api/v1/vehicles/veh_0001/fuel-entries",
			body:    `{"occurred_on":"2026-08-23","quantity":"1.12345","unit":"gallon_us","total":"2.00","currency":"USD"}`,
			headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": "decimal-1"},
			want:    http.StatusUnprocessableEntity,
		},
	}
}

func runMountedStatusCase(t *testing.T, server *httptest.Server, token string, logs *bytes.Buffer, testCase mountedStatusCase) {
	t.Helper()
	logs.Reset()
	request, err := http.NewRequest(testCase.method, server.URL+testCase.path, strings.NewReader(testCase.body))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range testCase.headers {
		request.Header.Set(key, value)
	}
	if !testCase.unauthenticated {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	// When
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	responseBody, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	// Then
	if readErr != nil || closeErr != nil {
		t.Fatalf("response body error: %v / %v", readErr, closeErr)
	}
	if response.StatusCode != testCase.want || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/problem+json") {
		t.Errorf("response = %d %q %s", response.StatusCode, response.Header.Get("Content-Type"), responseBody)
	}
	requestID := response.Header.Get("X-Request-ID")
	if requestID == "" || response.Header.Get("Trace-Id") == "" || !strings.Contains(logs.String(), requestID) {
		t.Errorf("request ID correlation failed: header=%q logs=%s", requestID, logs.String())
	}
}

func TestMountedAPI_rate_limit_and_timeout_are_problem_responses(t *testing.T) {
	assertMountedRateLimit(t)
	assertMountedTimeout(t)
}

func assertMountedRateLimit(t *testing.T) {
	t.Helper()
	rateStore := securitytest.NewRateStore()
	limiter := security.NewRateLimiter(rateStore, e2eClock{now: time.Unix(100, 0).UTC()}, security.RateLimit{Limit: 1, Window: time.Minute})
	server, token, _ := newMountedE2EServer(t, &limiter, 100*time.Millisecond)
	if token == "" {
		t.Fatal("test PAT is empty")
	}
	client := server.Client()
	request, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/vehicles", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	// When
	first, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	firstBody, readErr := io.ReadAll(first.Body)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if closeErr := first.Body.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	second, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := second.Body.Close(); closeErr != nil {
			t.Errorf("close rate response: %v", closeErr)
		}
	})
	// Then
	if first.StatusCode != http.StatusOK || second.StatusCode != http.StatusTooManyRequests || !strings.HasPrefix(second.Header.Get("Content-Type"), "application/problem+json") {
		secondBody, secondReadErr := io.ReadAll(second.Body)
		if secondReadErr != nil {
			t.Fatal(secondReadErr)
		}
		t.Fatalf("rate responses = %d %s, %d %q %s", first.StatusCode, firstBody, second.StatusCode, second.Header.Get("Content-Type"), secondBody)
	}
	if second.Header.Get("RateLimit-Limit") == "" || second.Header.Get("RateLimit-Remaining") == "" || second.Header.Get("RateLimit-Reset") == "" {
		t.Fatal("rate-limit headers missing")
	}
}

func assertMountedTimeout(t *testing.T) {
	t.Helper()
	timeoutServer, timeoutToken, _ := newMountedE2EServer(t, nil, time.Millisecond)
	timeoutRequest, err := http.NewRequest(http.MethodGet, timeoutServer.URL+"/api/v1/vehicles/slow0000", nil)
	if err != nil {
		t.Fatal(err)
	}
	timeoutRequest.Header.Set("Authorization", "Bearer "+timeoutToken)
	// When
	timeoutResponse, err := timeoutServer.Client().Do(timeoutRequest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := timeoutResponse.Body.Close(); closeErr != nil {
			t.Errorf("close timeout response: %v", closeErr)
		}
	})
	// Then
	if timeoutResponse.StatusCode != http.StatusGatewayTimeout || !strings.HasPrefix(timeoutResponse.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("timeout response = %d %q", timeoutResponse.StatusCode, timeoutResponse.Header.Get("Content-Type"))
	}
}

func newMountedE2EServer(t *testing.T, limiter *security.RateLimiter, timeout time.Duration) (*httptest.Server, string, *bytes.Buffer) {
	t.Helper()
	contract, err := contractapi.Contract()
	if err != nil {
		t.Fatal(err)
	}
	patStore := securitytest.NewPATStore()
	patService := security.NewPATService(patStore, e2eClock{now: time.Unix(100, 0).UTC()})
	issued, err := patService.Issue(context.Background(), security.PATIssue{
		Principal: "user-1", Name: "e2e", Scopes: []security.Scope{
			security.ScopeVehiclesRead, security.ScopeVehiclesWrite, security.ScopeFuelEntriesWrite,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := issued.Reveal()
	if err != nil {
		t.Fatal(err)
	}
	handler, err := Handler(e2eStrictServer{}, Options{PAT: &patService, Document: contract, RateLimiter: limiter, RequestTimeout: timeout})
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	outer := httpserver.New(httpserver.Config{Address: "127.0.0.1:0"}, httpserver.Dependencies{
		Clock: e2eClock{now: time.Unix(100, 0).UTC()}, IDs: httpserver.RandomIDs{}, Logger: slog.New(slog.NewTextHandler(logs, nil)),
	}, httpserver.RoutesWithAPIAndWeb(handler, nil))
	server := httptest.NewServer(outer.Handler())
	t.Cleanup(server.Close)
	return server, token, logs
}
