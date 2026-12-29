package domain

import "strings"

// RawID is untrusted identifier input accepted by smart constructors.
type RawID string

// VehicleID identifies a vehicle.
type (
	VehicleID struct{ value string }
	// FillID identifies a fill event.
	FillID struct{ value string }
)

func newID(raw RawID, field string) (string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", fieldError(field, ErrEmptyValue)
	}
	return value, nil
}

// NewVehicleID parses a vehicle identifier.
func NewVehicleID(raw RawID) (VehicleID, error) {
	value, err := newID(raw, "vehicle_id")
	return VehicleID{value: value}, err
}

// NewFillID parses a fill identifier.
func NewFillID(raw RawID) (FillID, error) {
	value, err := newID(raw, "fill_id")
	return FillID{value: value}, err
}

func (id VehicleID) String() string { return id.value }
func (id FillID) String() string    { return id.value }
