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
		func() error { _, err := NewTripID(""); return err },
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

func TestMoneyAndVehicleConstructors_reject_invalid_values(t *testing.T) {
	// Given
	currency, err := NewCurrency("USD")
	if err != nil {
		t.Fatal(err)
	}
	// When
	_, moneyErr := NewMoney("1", Currency{})
	_, amountErr := NewMoney("1.0000001", currency)
	_, vehicleErr := NewVehicle(VehicleID{}, NewLiquidVehicle(), NewActiveVehicle())
	// Then
	if !errors.Is(moneyErr, ErrInvalidCurrency) || !errors.Is(amountErr, ErrDecimalPrecision) || !errors.Is(vehicleErr, ErrEmptyValue) {
		t.Fatalf("money = %v, amount = %v, vehicle = %v", moneyErr, amountErr, vehicleErr)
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

func TestConversions_cover_each_distance_and_volume_direction(t *testing.T) {
	distanceTests := []struct {
		name string
		from DistanceUnit
		to   DistanceUnit
	}{
		{"km to mi", Kilometers, Miles},
		{"mi to km", Miles, Kilometers},
	}
	for _, test := range distanceTests {
		t.Run(test.name, func(t *testing.T) {
			// When
			distance, err := NewDistance("1", test.from)
			if err != nil {
				t.Fatal(err)
			}
			converted, err := distance.ConvertTo(test.to)
			// Then
			if err != nil || converted.Unit() != test.to || converted.String() == "0" {
				t.Fatalf("converted = %v, error = %v", converted, err)
			}
		})
	}
	volumeTests := []struct {
		name string
		from VolumeUnit
		to   VolumeUnit
	}{
		{"l to us gal", Liters, GallonsUS},
		{"l to imp gal", Liters, GallonsImperial},
		{"us gal to l", GallonsUS, Liters},
		{"imp gal to l", GallonsImperial, Liters},
	}
	for _, test := range volumeTests {
		t.Run(test.name, func(t *testing.T) {
			// When
			volume, err := NewVolume("1", test.from)
			if err != nil {
				t.Fatal(err)
			}
			converted, err := volume.ConvertTo(test.to)
			// Then
			if err != nil || converted.Unit() != test.to || converted.String() == "0" {
				t.Fatalf("converted = %v, error = %v", converted, err)
			}
		})
	}
}
