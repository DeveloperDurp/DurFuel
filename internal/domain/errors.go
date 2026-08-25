package domain

import "fmt"

var (
	// ErrNegativeValue identifies a value below zero.
	ErrNegativeValue = &FieldError{Code: "negative_value"}
	// ErrDecimalPrecision identifies unsupported decimal precision.
	ErrDecimalPrecision = &FieldError{Code: "decimal_precision"}
	// ErrInvalidCurrency identifies a non-ISO currency.
	ErrInvalidCurrency = &FieldError{Code: "invalid_currency"}
	// ErrInvalidUnit identifies an unsupported unit.
	ErrInvalidUnit = &FieldError{Code: "invalid_unit"}
	// ErrEmptyValue identifies missing required input.
	ErrEmptyValue = &FieldError{Code: "empty_value"}
	// ErrInvalidTime identifies an occurrence without zone information.
	ErrInvalidTime = &FieldError{Code: "invalid_time"}
	// ErrZeroDenominator identifies a division by zero.
	ErrZeroDenominator = &FieldError{Code: "zero_denominator"}
	// ErrUninitializedValue identifies a reachable but invalid zero value.
	ErrUninitializedValue = &FieldError{Code: "uninitialized_value"}
)

// FieldError identifies a typed domain field failure.
type FieldError struct {
	Field string
	Code  string
	Value string
}

// Is matches field errors by stable error code.
func (e *FieldError) Is(target error) bool {
	other, ok := target.(*FieldError)
	return ok && e.Code == other.Code
}

func (e *FieldError) Error() string {
	if e.Field == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Code)
}

func fieldError(field string, base *FieldError, value string) error {
	return &FieldError{Field: field, Code: base.Code, Value: value}
}
