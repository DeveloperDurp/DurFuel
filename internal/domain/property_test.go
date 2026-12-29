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
		delta := new(big.Rat).Sub(back.value.value, want.value)
		if delta.Abs(delta).Cmp(decimalRatio(5, 1000000).value) > 0 {
			t.Fatalf("round trip delta = %s", delta)
		}
	})
}

func decimalText(value int64) string { return strconv.FormatInt(value, 10) }
