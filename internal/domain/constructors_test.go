package domain

import (
	"errors"
	"testing"
	"time"
)

func TestIDConstructors_reject_empty_values(t *testing.T) {
	tests := []func() error{
		func() error { _, err := NewVehicleID(""); return err },
		func() error { _, err := NewFillID(""); return err },
	}
	for index, makeID := range tests {
		t.Run(string(rune('a'+index)), func(t *testing.T) {
			// When
			err := makeID()
			// Then
			if !errors.Is(err, ErrEmptyValue) {
				t.Fatalf("error = %v, want empty value", err)
			}
		})
	}
}

func TestMoneyConstructors_reject_invalid_values(t *testing.T) {
	// Given
	currency, err := NewCurrency("USD")
	if err != nil {
		t.Fatal(err)
	}
	// When
	_, moneyErr := NewMoney("1", Currency{})
	_, amountErr := NewMoney("1.0000001", currency)
	// Then
	if !errors.Is(moneyErr, ErrInvalidCurrency) || !errors.Is(amountErr, ErrDecimalPrecision) {
		t.Fatalf("money = %v, amount = %v", moneyErr, amountErr)
	}
}

func TestOccurrenceTime_rejects_unnamed_time(t *testing.T) {
	// Given
	value := time.Date(2026, time.August, 23, 12, 0, 0, 0, time.FixedZone("", 3600))
	// When
	_, err := NewOccurrenceTime(value)
	// Then
	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want invalid time", err)
	}
}

func TestOccurrenceTime_rejectsZero(t *testing.T) {
	_, err := NewOccurrenceTime(time.Time{})
	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("zero time error = %v", err)
	}
}
