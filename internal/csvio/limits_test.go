package csvio

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCSV_Parse_reports_typed_errors_for_schema_and_limits(t *testing.T) {
	//nolint:govet // table order mirrors the test case narrative.
	tests := []struct {
		limits Limits
		name   string
		input  string
		code   string
	}{
		{limits: DefaultOptions().Limits, name: "schema version", input: strings.Replace(roundTripCSV, "1,car-1", "2,car-1", 1), code: "schema_version_mismatch"},
		{limits: DefaultOptions().Limits, name: "missing headers", input: "vehicle_id\ncar-1\n", code: "missing_headers"},
		{limits: Limits{MaxFileBytes: 1 << 20, MaxRowBytes: 1 << 20, MaxFieldBytes: 2, MaxRows: 10}, name: "field limit", input: roundTripCSV, code: "limit_exceeded"},
		{limits: Limits{MaxFileBytes: 1 << 20, MaxRowBytes: 1 << 20, MaxFieldBytes: 1 << 20, MaxRows: 1}, name: "row limit", input: roundTripCSV + roundTripCSV[strings.Index(roundTripCSV, "1,car-1"):], code: "limit_exceeded"},
		{limits: Limits{MaxFileBytes: 16, MaxRowBytes: 1 << 20, MaxFieldBytes: 1 << 20, MaxRows: 10}, name: "file limit", input: roundTripCSV, code: "file_limit_exceeded"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// When
			_, err := Parse(context.Background(), strings.NewReader(test.input), Options{Limits: test.limits}, func(Record) error { return nil })
			// Then
			if err == nil || !strings.Contains(err.Error(), test.code) {
				t.Fatalf("error = %v, want %s", err, test.code)
			}
		})
	}
}

func TestCSV_Parse_clamps_caller_limits_to_hard_defaults(t *testing.T) {
	// Given
	requested := Limits{
		MaxFileBytes:  hardLimits().MaxFileBytes + 1,
		MaxRowBytes:   hardLimits().MaxRowBytes + 1,
		MaxFieldBytes: hardLimits().MaxFieldBytes + 1,
		MaxRows:       hardLimits().MaxRows + 1,
	}

	// When
	got := boundedLimits(requested)

	// Then
	if got != hardLimits() {
		t.Fatalf("limits = %#v, want %#v", got, hardLimits())
	}
}

func TestCSV_Parse_rejects_input_over_hard_file_and_field_limits(t *testing.T) {
	// Given
	oversizedFile := strings.Repeat("x", int(hardLimits().MaxFileBytes)+1)
	oversizedField := strings.Replace(roundTripCSV, "Station A", strings.Repeat("x", hardLimits().MaxFieldBytes+1), 1)

	// When
	_, fileErr := Parse(context.Background(), strings.NewReader(oversizedFile), Options{Limits: Limits{
		MaxFileBytes: hardLimits().MaxFileBytes + 1, MaxRowBytes: hardLimits().MaxRowBytes + 1,
		MaxFieldBytes: hardLimits().MaxFieldBytes + 1, MaxRows: hardLimits().MaxRows + 1,
	}}, func(Record) error { return nil })
	_, fieldErr := Parse(context.Background(), strings.NewReader(oversizedField), Options{Limits: Limits{
		MaxFileBytes: hardLimits().MaxFileBytes + 1, MaxRowBytes: hardLimits().MaxRowBytes + 1,
		MaxFieldBytes: hardLimits().MaxFieldBytes + 1, MaxRows: hardLimits().MaxRows + 1,
	}}, func(Record) error { return nil })

	// Then
	if !strings.Contains(fileErr.Error(), "file_limit_exceeded") || !strings.Contains(fieldErr.Error(), "limit_exceeded") {
		t.Fatalf("file error = %v, field error = %v", fileErr, fieldErr)
	}
}

func TestCSV_Parse_rejects_malformed_decimal_date_and_currency(t *testing.T) {
	tests := []struct {
		name  string
		input string
		field string
	}{
		{"decimal", strings.Replace(roundTripCSV, ",40,l,", ",1.0000001,l,", 1), "volume"},
		{"date", strings.Replace(roundTripCSV, "2026-08-23T12:34:56-04:00", "2026-02-30T12:34:56-04:00", 1), "occurrence_time"},
		{"currency", strings.Replace(roundTripCSV, ",USD,full", ",BRL,full", 1), "currency"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// When
			_, err := Parse(context.Background(), strings.NewReader(test.input), DefaultOptions(), func(Record) error { return nil })
			// Then
			var rowErr *RowError
			if !errors.As(err, &rowErr) || rowErr.Field != test.field {
				t.Fatalf("error = %v, field = %q", err, test.field)
			}
		})
	}
}

func FuzzCSV_Parse_is_bounded(f *testing.F) {
	f.Add(roundTripCSV)
	f.Add("schema_version,vehicle_id\n1,\"unterminated\n")
	f.Fuzz(func(t *testing.T, input string) {
		limits := Limits{MaxFileBytes: 4096, MaxRowBytes: 1024, MaxFieldBytes: 256, MaxRows: 8}
		if _, err := Parse(context.Background(), strings.NewReader(input), Options{Limits: limits}, func(Record) error { return nil }); err != nil {
			t.Log("bounded rejection:", err)
		}
	})
}
