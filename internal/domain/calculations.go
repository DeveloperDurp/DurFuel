// Package domain contains validated pure values and calculation contracts.
package domain

// RatioOfTotals calculates aggregate distance per volume without averaging intervals.
func RatioOfTotals(distance Distance, volume Volume) (Decimal, error) {
	if !distance.value.initialized() || !volume.value.initialized() {
		return Decimal{}, ErrUninitializedValue
	}
	if volume.value.IsZero() {
		return Decimal{}, ErrZeroDenominator
	}
	convertedDistance, err := distance.ConvertTo(Kilometers)
	if err != nil {
		return Decimal{}, err
	}
	convertedVolume, err := volume.ConvertTo(Liters)
	if err != nil {
		return Decimal{}, err
	}
	return convertedDistance.value.Div(convertedVolume.value)
}
