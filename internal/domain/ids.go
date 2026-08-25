package domain

import "strings"

// RawID is untrusted identifier input accepted by smart constructors.
type RawID string

// VehicleID identifies a vehicle.
type (
	VehicleID struct{ value string }
	// FillID identifies a fill event.
	FillID struct{ value string }
	// TripID identifies a trip event.
	TripID struct{ value string }
)

func newID(raw RawID, field string) (string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", fieldError(field, ErrEmptyValue, value)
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

// NewTripID parses a trip identifier.
func NewTripID(raw RawID) (TripID, error) {
	value, err := newID(raw, "trip_id")
	return TripID{value: value}, err
}

func (id VehicleID) String() string { return id.value }
func (id FillID) String() string    { return id.value }
func (id TripID) String() string    { return id.value }
