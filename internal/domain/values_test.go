package domain

import (
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestDecimalValues_reject_invalid_boundaries(t *testing.T) {
	tests := []func() error{
		func() error { _, err := NewDistance("-1", Kilometers); return err },
		func() error { _, err := NewVolume("1.0000001", Liters); return err },
		func() error { _, err := NewCurrency("US"); return err },
		func() error { _, err := NewVolumeUnit("gal"); return err },
		func() error { _, err := NewDecimal("3/2"); return err },
		func() error { _, err := NewDecimal("1e2"); return err },
		func() error { _, err := NewDecimal("."); return err },
		func() error { _, err := NewDecimal("1.2.3"); return err },
		func() error { _, err := NewDecimal(""); return err },
	}
	for index, makeError := range tests {
		t.Run(string(rune('a'+index)), func(t *testing.T) {
			// When
			err := makeError()
			// Then
			var fieldErr *FieldError
			if !errors.As(err, &fieldErr) {
				t.Fatalf("error = %v, want typed error", err)
			}
			if fieldErr.Code == "" {
				t.Fatal("typed error code is empty")
			}
		})
	}
}

func TestCurrency_matches_database_iso4217_shape(t *testing.T) {
	tests := []struct {
		name string
		raw  RawCurrency
		want bool
	}{
		{"AUD", "AUD", true},
		{"CAD", "CAD", true},
		{"CHF", "CHF", true},
		{"CNY", "CNY", true},
		{"EUR", "EUR", true},
		{"GBP", "GBP", true},
		{"HKD", "HKD", true},
		{"INR", "INR", true},
		{"JPY", "JPY", true},
		{"KRW", "KRW", true},
		{"NOK", "NOK", true},
		{"NZD", "NZD", true},
		{"SEK", "SEK", true},
		{"SGD", "SGD", true},
		{"USD", "USD", true},
		{"ZAR", "ZAR", true},
		{"BRL", "BRL", false},
		{"PLN", "PLN", false},
		{"lowercase", "usd", false},
		{"two letters", "US", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// When
			_, err := NewCurrency(test.raw)
			// Then
			if (err == nil) != test.want {
				t.Fatalf("error = %v, want valid = %t", err, test.want)
			}
		})
	}
}

func TestCurrency_domain_set_matches_database_check(t *testing.T) {
	// Given
	migration, err := os.ReadFile("../../db/migrations/202608230003_vehicles_fuel.sql")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`currency IN \(([^)]*)\)`)
	matches := pattern.FindSubmatch(migration)
	if len(matches) != 2 {
		t.Fatal("currency CHECK allowlist not found")
	}
	databaseCodes := regexp.MustCompile(`[A-Z]{3}`).FindAllString(string(matches[1]), -1)
	domainCodes := append([]string(nil), supportedISO4217Currencies[:]...)
	sort.Strings(databaseCodes)
	sort.Strings(domainCodes)
	// When
	// Then
	if strings.Join(databaseCodes, ",") != strings.Join(domainCodes, ",") {
		t.Fatalf("database currencies = %v, domain currencies = %v", databaseCodes, domainCodes)
	}
}

func TestRatioOfTotals_zero_values_return_typed_errors(t *testing.T) {
	// Given
	inputs := []struct {
		distance Distance
		volume   Volume
	}{
		{},
		{distance: Distance{}, volume: Volume{value: Decimal{value: decimalRatio(1, 1).value}, unit: Liters}},
	}
	for _, input := range inputs {
		// When
		_, err := RatioOfTotals(input.distance, input.volume)
		// Then
		var fieldErr *FieldError
		if !errors.As(err, &fieldErr) {
			t.Fatalf("error = %v, want typed error", err)
		}
	}
}

func TestSmartConstructors_cover_ids_money_vehicle_and_variants(t *testing.T) {
	// Given
	constructors := []func() error{
		func() error { _, err := NewVehicleID("vehicle-1"); return err },
		func() error { _, err := NewFillID("fill-1"); return err },
		func() error { _, err := NewTripID("trip-1"); return err },
		func() error {
			currency, err := NewCurrency("USD")
			if err != nil {
				return err
			}
			_, err = NewMoney("1.25", currency)
			return err
		},
		func() error {
			id, err := NewVehicleID("vehicle-1")
			if err != nil {
				return err
			}
			_, err = NewVehicle(id, NewLiquidVehicle(), NewActiveVehicle())
			return err
		},
		func() error {
			if NewDistancePerVolume() == nil || NewVolumePerDistance() == nil {
				return ErrEmptyValue
			}
			return nil
		},
		func() error {
			if NewFullFill() == nil || NewPartialFill() == nil {
				return ErrEmptyValue
			}
			return nil
		},
	}
	for index, construct := range constructors {
		t.Run(string(rune('a'+index)), func(t *testing.T) {
			// When
			err := construct()
			// Then
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConversions_reject_invalid_target_units(t *testing.T) {
	// Given
	distance, err := NewDistance("1", Kilometers)
	if err != nil {
		t.Fatal(err)
	}
	volume, err := NewVolume("1", Liters)
	if err != nil {
		t.Fatal(err)
	}
	// When
	_, distanceErr := distance.ConvertTo(DistanceUnit(99))
	_, volumeErr := volume.ConvertTo(VolumeUnit(99))
	// Then
	if !errors.Is(distanceErr, ErrInvalidUnit) || !errors.Is(volumeErr, ErrInvalidUnit) {
		t.Fatalf("distance error = %v, volume error = %v", distanceErr, volumeErr)
	}
}

func TestDistance_conversion_round_trip(t *testing.T) {
	// Given
	distance, err := NewDistance("100", Kilometers)
	if err != nil {
		t.Fatal(err)
	}
	// When
	miles, err := distance.ConvertTo(Miles)
	if err != nil {
		t.Fatal(err)
	}
	got, err := miles.ConvertTo(Kilometers)
	if err != nil {
		t.Fatal(err)
	}
	// Then
	if got.String() != "100" {
		t.Fatalf("round trip = %s, want 100", got)
	}
}

func TestVolume_conversion_supports_us_and_imperial_gallons(t *testing.T) {
	tests := []func() (string, error){
		func() (string, error) {
			volume, err := NewVolume("10", Liters)
			if err != nil {
				return "", err
			}
			converted, err := volume.ConvertTo(GallonsUS)
			return converted.String(), err
		},
		func() (string, error) {
			volume, err := NewVolume("10", Liters)
			if err != nil {
				return "", err
			}
			converted, err := volume.ConvertTo(GallonsImperial)
			return converted.String(), err
		},
	}
	wants := []string{"2.641721", "2.199692"}
	for index, makeVolume := range tests {
		t.Run(string(rune('a'+index)), func(t *testing.T) {
			// When
			converted, err := makeVolume()
			// Then
			if err != nil {
				t.Fatal(err)
			}
			want := wants[index]
			if converted != want {
				t.Fatalf("converted = %s, want %s", converted, want)
			}
		})
	}
}

func TestOccurrenceTime_requires_zone_and_offset(t *testing.T) {
	// Given
	instant := time.Date(2026, time.August, 23, 12, 0, 0, 0, time.FixedZone("BST", 3600))
	// When
	occurrence, err := NewOccurrenceTime(instant)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if occurrence.OffsetSeconds() != 3600 || occurrence.Zone() != "BST" {
		t.Fatalf("occurrence = %s %d, want BST +3600", occurrence.Zone(), occurrence.OffsetSeconds())
	}
}

func TestFuelEconomy_uses_ratio_of_totals(t *testing.T) {
	// Given
	distance, err := NewDistance("300", Kilometers)
	if err != nil {
		t.Fatal(err)
	}
	volume, err := NewVolume("20", Liters)
	if err != nil {
		t.Fatal(err)
	}
	// When
	economy, err := RatioOfTotals(distance, volume)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if economy.String() != "15" {
		t.Fatalf("economy = %s, want 15", economy)
	}
}
