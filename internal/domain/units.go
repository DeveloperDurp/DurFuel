package domain

import "strings"

// DistanceUnit identifies a distance representation.
type DistanceUnit uint8

const (
	// Kilometers is the SI distance unit.
	Kilometers DistanceUnit = iota + 1
	// Miles is the statute-mile distance unit.
	Miles
)

// VolumeUnit identifies a liquid volume representation.
type VolumeUnit uint8

const (
	// Liters is the SI liquid volume unit.
	Liters VolumeUnit = iota + 1
	// GallonsUS is the US liquid gallon.
	GallonsUS
	// GallonsImperial is the UK imperial liquid gallon.
	GallonsImperial
)

// Distance is a non-negative decimal with a distance unit.
type Distance struct {
	value Decimal
	unit  DistanceUnit
}

// Volume is a non-negative decimal with a liquid volume unit.
type Volume struct {
	value Decimal
	unit  VolumeUnit
}

// NewDistance parses a distance in the supplied unit.
func NewDistance(raw RawDecimal, unit DistanceUnit) (Distance, error) {
	value, err := NewDecimal(raw)
	if err != nil {
		return Distance{}, err
	}
	if unit != Kilometers && unit != Miles {
		return Distance{}, ErrInvalidUnit
	}
	return Distance{value: value, unit: unit}, nil
}

// NewVolume parses a volume in the supplied unit.
func NewVolume(raw RawDecimal, unit VolumeUnit) (Volume, error) {
	value, err := NewDecimal(raw)
	if err != nil {
		return Volume{}, err
	}
	if unit != Liters && unit != GallonsUS && unit != GallonsImperial {
		return Volume{}, ErrInvalidUnit
	}
	return Volume{value: value, unit: unit}, nil
}

// NewVolumeUnit parses an explicit volume unit token.
func NewVolumeUnit(raw RawUnit) (VolumeUnit, error) {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "l":
		return Liters, nil
	case "gal_us":
		return GallonsUS, nil
	case "gal_imp":
		return GallonsImperial, nil
	default:
		return 0, fieldError("volume_unit", ErrInvalidUnit)
	}
}

// RawUnit is untrusted unit input.
type RawUnit string

// ConvertTo returns the distance in unit.
func (d Distance) ConvertTo(unit DistanceUnit) (Distance, error) {
	if unit != Kilometers && unit != Miles {
		return Distance{}, ErrInvalidUnit
	}
	if d.unit == unit {
		return d, nil
	}
	if d.unit == Kilometers {
		return Distance{value: d.value.Mul(decimalRatio(1000000, 1609344)), unit: unit}, nil
	}
	return Distance{value: d.value.Mul(decimalRatio(1609344, 1000000)), unit: unit}, nil
}

// ConvertTo returns the volume in unit.
func (v Volume) ConvertTo(unit VolumeUnit) (Volume, error) {
	if unit != Liters && unit != GallonsUS && unit != GallonsImperial {
		return Volume{}, ErrInvalidUnit
	}
	if v.unit == unit {
		return v, nil
	}
	liters := v.value
	switch v.unit {
	case Liters:
	case GallonsUS:
		liters = liters.Mul(decimalRatio(3785411784, 1000000000))
	case GallonsImperial:
		liters = liters.Mul(decimalRatio(454609, 100000))
	}
	if unit == Liters {
		return Volume{value: liters, unit: unit}, nil
	}
	if unit == GallonsUS {
		return Volume{value: liters.Mul(decimalRatio(1000000000, 3785411784)), unit: unit}, nil
	}
	return Volume{value: liters.Mul(decimalRatio(100000, 454609)), unit: unit}, nil
}

func (d Distance) String() string { return d.value.String() }
func (v Volume) String() string   { return v.value.String() }

// Unit returns the distance unit.
func (d Distance) Unit() DistanceUnit { return d.unit }

// Unit returns the volume unit.
func (v Volume) Unit() VolumeUnit { return v.unit }

// Value returns the exact distance in its current unit.
func (d Distance) Value() Decimal { return d.value }

// Value returns the exact volume in its current unit.
func (v Volume) Value() Decimal { return v.value }

// NewDistanceUnit parses an explicit distance unit token.
func NewDistanceUnit(raw RawUnit) (DistanceUnit, error) {
	switch raw {
	case "km":
		return Kilometers, nil
	case "mi":
		return Miles, nil
	default:
		return 0, fieldError("distance_unit", ErrInvalidUnit)
	}
}

func (u DistanceUnit) String() string {
	switch u {
	case Kilometers:
		return "km"
	case Miles:
		return "mi"
	default:
		return ""
	}
}

func (u VolumeUnit) String() string {
	switch u {
	case Liters:
		return "l"
	case GallonsUS:
		return "gal_us"
	case GallonsImperial:
		return "gal_imp"
	default:
		return ""
	}
}
