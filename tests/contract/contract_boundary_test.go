package contract_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestContract_enforcesCreateAndConditionalWriteHeaders(t *testing.T) {
	// Given
	document := loadContract(t)

	// When
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation == nil {
				continue
			}
			if method == "POST" && !operationHasParameter(operation, "Idempotency-Key") {
				t.Errorf("%s %s does not require Idempotency-Key", method, path)
			}
			if (method == "PATCH" || method == "DELETE") && !operationHasParameter(operation, "If-Match") {
				t.Errorf("%s %s does not require If-Match", method, path)
			}
		}
	}

	// Then
	pathItem := document.Paths.Find("/api/v1/me")
	if pathItem == nil || pathItem.Get == nil {
		t.Fatal("GET /api/v1/me operation is missing")
	}
	if responseDeclared(pathItem.Get, 418) {
		t.Fatal("undocumented response code was accepted")
	}
}

func TestContract_declaresCreationAndCSVResponseHeaders(t *testing.T) {
	// Given
	document := loadContract(t)

	// When
	vehicleCreate := document.Paths.Find("/api/v1/vehicles").Post
	entryCreate := document.Paths.Find("/api/v1/vehicles/{id}/fuel-entries").Post
	csvExport := document.Paths.Find("/api/v1/exports/fuel-entries.csv").Get

	// Then
	if vehicleCreate.Responses.Status(201).Value.Headers["Location"] == nil {
		t.Fatal("vehicle creation does not declare Location")
	}
	if entryCreate.Responses.Status(201).Value.Headers["Location"] == nil {
		t.Fatal("fuel-entry creation does not declare Location")
	}
	if csvExport.Responses.Status(200).Value.Headers["Content-Disposition"] == nil {
		t.Fatal("CSV export does not declare Content-Disposition")
	}
	if document.Paths.Find("/api/v1/vehicles/{id}").Delete != nil {
		t.Fatal("vehicle deletion must not be exposed")
	}
}

func TestContract_rejectsPOSTWithoutIdempotencyKey(t *testing.T) {
	// Given
	document := loadContract(t)
	router, err := gorillamux.NewRouter(document)
	if err != nil {
		t.Fatalf("build OpenAPI router: %v", err)
	}
	request, err := http.NewRequest(http.MethodPost, "https://api.example.com/api/v1/vehicles", bytes.NewBufferString(`{"name":"Work truck","fuel_unit":"gallon_us","currency":"USD"}`))
	if err != nil {
		t.Fatalf("build vehicle create request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	route, pathParams, err := router.FindRoute(request)
	if err != nil {
		t.Fatalf("find vehicle create route: %v", err)
	}

	// When
	err = openapi3filter.ValidateRequest(context.Background(), &openapi3filter.RequestValidationInput{
		Request:    request,
		PathParams: pathParams,
		Route:      route,
		Options: &openapi3filter.Options{
			AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
		},
	})

	// Then
	if err == nil {
		t.Fatal("POST without Idempotency-Key passed request validation")
	}
}

func TestContract_rejectsUndeclaredResponseStatus(t *testing.T) {
	// Given
	document := loadContract(t)
	router, err := gorillamux.NewRouter(document)
	if err != nil {
		t.Fatalf("build OpenAPI router: %v", err)
	}
	request, err := http.NewRequest(http.MethodGet, "https://api.example.com/api/v1/me", nil)
	if err != nil {
		t.Fatalf("build profile request: %v", err)
	}
	route, pathParams, err := router.FindRoute(request)
	if err != nil {
		t.Fatalf("find profile route: %v", err)
	}

	// When
	err = openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    request,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			},
		},
		Status:  http.StatusTeapot,
		Header:  http.Header{},
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	})

	// Then
	if err == nil {
		t.Fatal("undeclared 418 response passed response validation")
	}
}

func TestGeneratedOutput_isDeterministicWhenRegenerated(t *testing.T) {
	// Given
	generatedPath := filepath.Join("..", "..", "internal", "api", "gen", "api.gen.go")
	before, err := os.ReadFile(generatedPath)
	if err != nil {
		t.Fatalf("read generated output before regeneration: %v", err)
	}
	beforeHash := sha256.Sum256(before)

	// When
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "generate", "../../internal/api/gen")
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if runErr := command.Run(); runErr != nil {
		t.Fatalf("regenerate OpenAPI boundary: %v", runErr)
	}
	after, err := os.ReadFile(generatedPath)
	if err != nil {
		t.Fatalf("read generated output after regeneration: %v", err)
	}
	afterHash := sha256.Sum256(after)

	// Then
	if beforeHash != afterHash {
		t.Fatalf("generated output hash changed: before %x, after %x", beforeHash, afterHash)
	}
}

func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}
	return document
}

func operationHasParameter(operation *openapi3.Operation, name string) bool {
	for _, parameter := range operation.Parameters {
		if parameter.Value != nil && parameter.Value.Name == name && parameter.Value.Required {
			return true
		}
	}
	return false
}

func responseDeclared(operation *openapi3.Operation, status int) bool {
	if operation == nil {
		return false
	}
	return operation.Responses.Status(status) != nil
}
