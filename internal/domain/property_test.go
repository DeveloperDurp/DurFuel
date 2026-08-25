package domain

import (
	"math/big"
	"strconv"
	"testing"

	"pgregory.net/rapid"
)

func TestDistance_conversion_round_trip_within_display_tolerance(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Given
		input := rapid.Int64Range(1, 10000).Draw(t, "kilometers")
		distance, err := NewDistance(RawDecimal(decimalText(input)), Kilometers)
		if err != nil {
			t.Fatal(err)
		}
		// When
		miles, err := distance.ConvertTo(Miles)
		if err != nil {
			t.Fatal(err)
		}
		back, err := miles.ConvertTo(Kilometers)
		if err != nil {
			t.Fatal(err)
		}
		// Then
		want, err := NewDecimal(RawDecimal(decimalText(input)))
		if err != nil {
			t.Fatal(err)
		}
		delta := new(bigRat).Sub(back.value.value, want.value)
		if delta.Abs(delta).Cmp(decimalRatio(5, 1000000).value) > 0 {
			t.Fatalf("round trip delta = %s", delta)
		}
	})
}

func TestRatioOfTotals_is_invariant_to_interval_partition(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Given
		firstDistance := rapid.Int64Range(1, 500).Draw(t, "first_distance")
		secondDistance := rapid.Int64Range(1, 500).Draw(t, "second_distance")
		firstVolume := rapid.Int64Range(1, 100).Draw(t, "first_volume")
		secondVolume := rapid.Int64Range(1, 100).Draw(t, "second_volume")
		d1, err := NewDistance(RawDecimal(decimalText(firstDistance)), Kilometers)
		if err != nil {
			t.Fatal(err)
		}
		d2, err := NewDistance(RawDecimal(decimalText(secondDistance)), Kilometers)
		if err != nil {
			t.Fatal(err)
		}
		v1, err := NewVolume(RawDecimal(decimalText(firstVolume)), Liters)
		if err != nil {
			t.Fatal(err)
		}
		v2, err := NewVolume(RawDecimal(decimalText(secondVolume)), Liters)
		if err != nil {
			t.Fatal(err)
		}
		// When
		combinedDistance, err := NewDistance(RawDecimal(decimalText(firstDistance+secondDistance)), Kilometers)
		if err != nil {
			t.Fatal(err)
		}
		combinedVolume, err := NewVolume(RawDecimal(decimalText(firstVolume+secondVolume)), Liters)
		if err != nil {
			t.Fatal(err)
		}
		whole, err := RatioOfTotals(combinedDistance, combinedVolume)
		if err != nil {
			t.Fatal(err)
		}
		partitionedDistance := d1.value.Add(d2.value)
		partitionedVolume := v1.value.Add(v2.value)
		partitioned, err := partitionedDistance.Div(partitionedVolume)
		if err != nil {
			t.Fatal(err)
		}
		// Then
		if whole.String() != partitioned.String() {
			t.Fatalf("whole = %s, partitioned = %s", whole, partitioned)
		}
	})
}

func decimalText(value int64) string { return strconv.FormatInt(value, 10) }

type bigRat = big.Rat
