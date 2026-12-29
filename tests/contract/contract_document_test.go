package contract_test

import (
	"reflect"
	"testing"

	api "gitlab.com/fueltracker/fueltracker/internal/api/gen"
)

func TestContract_validatesDocumentAndExamples(t *testing.T) {
	if err := loadContract(t).Validate(t.Context()); err != nil {
		t.Fatalf("OpenAPI document is invalid: %v", err)
	}
}

func TestContract_enumeratesOperationsSecurityAndDeclaredResponses(t *testing.T) {
	document := loadContract(t)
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

	if methods := reflect.TypeOf((*api.StrictServerInterface)(nil)).Elem().NumMethod(); methods != len(seen) {
		t.Errorf("generated methods = %d, want %d", methods, len(seen))
	}
	if len(seen) != len(wantOperations) {
		t.Fatalf("operation count = %d, want %d", len(seen), len(wantOperations))
	}
}

func TestContract_rejectsMalformedBoundaryValues(t *testing.T) {
	document := loadContract(t)
	decimalRef := document.Components.Schemas["Decimal"]
	unitRef := document.Components.Schemas["FuelUnit"]
	if decimalRef == nil || decimalRef.Value == nil || unitRef == nil || unitRef.Value == nil {
		t.Fatal("required boundary schemas are missing")
	}
	decimal := decimalRef.Value
	unit := unitRef.Value

	numericMoneyError := decimal.VisitJSON(42.50)
	ambiguousUnitError := unit.VisitJSON("gallon")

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
