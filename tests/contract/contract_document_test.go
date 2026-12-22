package contract_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	api "gitlab.com/fueltracker/fueltracker/internal/api/gen"
)

func TestGeneratedAPI_exposesStrictServerAndClientContracts(t *testing.T) {
	// Given
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}

	// When
	// Then
	serverMethods := reflect.TypeOf((*api.StrictServerInterface)(nil)).Elem().NumMethod()
	clientMethods := reflect.TypeOf((*api.ClientInterface)(nil)).Elem().NumMethod()
	if serverMethods == 0 || clientMethods == 0 {
		t.Fatal("generated strict boundary interfaces expose no operations")
	}
	if validationErr := document.Validate(context.Background()); validationErr != nil {
		t.Fatalf("OpenAPI document is invalid: %v", err)
	}
	if document.Paths.Len() == 0 {
		t.Fatal("OpenAPI document declares no paths")
	}
}

func TestContract_enumeratesOperationsSecurityAndDeclaredResponses(t *testing.T) {
	// Given
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}
	wantOperations := map[string]bool{
		"/api/v1/me GET":                          true,
		"/api/v1/tokens POST":                     true,
		"/api/v1/vehicles GET":                    true,
		"/api/v1/vehicles POST":                   true,
		"/api/v1/vehicles/{id} GET":               true,
		"/api/v1/vehicles/{id} PATCH":             true,
		"/api/v1/vehicles/{id}/fuel-entries GET":  true,
		"/api/v1/vehicles/{id}/fuel-entries POST": true,
		"/api/v1/fuel-entries/{id} GET":           true,
		"/api/v1/fuel-entries/{id} PATCH":         true,
		"/api/v1/fuel-entries/{id} DELETE":        true,
		"/api/v1/statistics GET":                  true,
		"/api/v1/statistics/chart-series GET":     true,
		"/api/v1/exports/fuel-entries.csv GET":    true,
	}
	allowedScopes := map[string]bool{
		"vehicles:read": true, "vehicles:write": true,
		"fuel_entries:read": true, "fuel_entries:write": true,
		"stats:read": true, "exports:read": true,
	}

	// When
	seen := make(map[string]bool, len(wantOperations))
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			key := path + " " + method
			if !wantOperations[key] {
				t.Errorf("unexpected operation %s", key)
			}
			seen[key] = true
			if operation.OperationID == "" || operation.Responses == nil || operation.Responses.Len() == 0 {
				t.Errorf("%s lacks stable operationId or responses", key)
			}
			if operation.Security == nil || len(*operation.Security) != 1 || len((*operation.Security)[0]["bearerPAT"]) == 0 {
				t.Errorf("%s lacks bearer PAT security", key)
				continue
			}
			for _, scope := range (*operation.Security)[0]["bearerPAT"] {
				if !allowedScopes[scope] {
					t.Errorf("%s declares unknown scope %q", key, scope)
				}
			}
		}
	}

	// Then
	if len(seen) != len(wantOperations) {
		t.Fatalf("operation count = %d, want %d", len(seen), len(wantOperations))
	}
}

func TestContract_rejectsMalformedBoundaryValues(t *testing.T) {
	// Given
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}
	decimalRef := document.Components.Schemas["Decimal"]
	unitRef := document.Components.Schemas["FuelUnit"]
	if decimalRef == nil || decimalRef.Value == nil || unitRef == nil || unitRef.Value == nil {
		t.Fatal("required boundary schemas are missing")
	}
	decimal := decimalRef.Value
	unit := unitRef.Value

	// When
	numericMoneyError := decimal.VisitJSON(42.50)
	ambiguousUnitError := unit.VisitJSON("gallon")

	// Then
	if numericMoneyError == nil || ambiguousUnitError == nil {
		t.Fatal("malformed money or ambiguous unit unexpectedly passed schema validation")
	}

	tagRef := document.Components.Schemas["TagName"]
	if tagRef == nil || tagRef.Value == nil {
		t.Fatal("TagName schema is missing")
	}
	if tagRef.Value.VisitJSON("highway") != nil || tagRef.Value.VisitJSON("road trip") != nil {
		t.Fatal("valid tag names were rejected by TagName schema")
	}
	for _, bad := range []string{"", "   ", "a,b", "a|b", "012345678901234567890123456789012345678901234567890"} {
		if tagRef.Value.VisitJSON(bad) == nil {
			t.Errorf("malformed tag %q unexpectedly passed TagName schema validation", bad)
		}
	}
}

func TestContract_validatesAllDocumentedExamples(t *testing.T) {
	// Given
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}

	// When
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			validateOperationExamples(t, path, method, operation)
		}
	}

	// Then
	if document.Paths.Len() == 0 {
		t.Fatal("example validation had no operations")
	}
}

func normalizeJSONValue(t *testing.T, value any) any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal example: %v", err)
	}
	var normalized any
	if unmarshalErr := json.Unmarshal(encoded, &normalized); unmarshalErr != nil {
		t.Fatalf("normalize example: %v", err)
	}
	return normalized
}

func validateOperationExamples(t *testing.T, path, method string, operation *openapi3.Operation) {
	for status, responseRef := range operation.Responses.Map() {
		validateResponseExamples(t, path, method, status, responseRef)
	}
}

func validateResponseExamples(t *testing.T, path, method, status string, responseRef *openapi3.ResponseRef) {
	if responseRef == nil || responseRef.Value == nil {
		return
	}
	for _, media := range responseRef.Value.Content {
		if media.Schema == nil || len(media.Examples) == 0 {
			continue
		}
		for name, exampleRef := range media.Examples {
			if exampleRef == nil || exampleRef.Value == nil {
				continue
			}
			value := normalizeJSONValue(t, exampleRef.Value.Value)
			if validationErr := media.Schema.Value.VisitJSON(value); validationErr != nil {
				t.Errorf("%s %s response %s %s example: %v", method, path, status, name, validationErr)
			}
		}
	}
}
