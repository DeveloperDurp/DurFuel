package contract_test

import (
	"bytes"
	"context"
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
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	output := filepath.Join(t.TempDir(), "api.gen.go")
	command := exec.CommandContext(ctx, "go", "tool", "oapi-codegen",
		"-config", "../../api/oapi-codegen.yaml", "-o", output, "../../api/openapi.yaml")
	if logs, runErr := command.CombinedOutput(); runErr != nil {
		t.Fatalf("regenerate OpenAPI boundary: %v\n%s", runErr, logs)
	}
	after, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read regenerated output: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("generated output changed, run go generate ./internal/api/gen")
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
