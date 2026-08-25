package fuelentry

import (
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func parseInput(ownerID, vehicleID, entryID uuid.UUID, input Input) (store.EntryInput, error) {
	if input.FillStatus == "missed" {
		if input.Volume != "" || input.UnitPrice != "" || input.Currency != "" {
			return store.EntryInput{}, ErrMissedVolume
		}
		return store.EntryInput{
			ID: entryID, UserID: ownerID, VehicleID: vehicleID, EpochID: input.EpochID,
			OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
			VehicleMode: input.VehicleMode, Notes: textPtr(input.Notes),
		}, nil
	}
	if input.Volume == "" {
		return store.EntryInput{}, ErrZeroVolume
	}
	volume, err := domain.NewVolume(domain.RawDecimal(input.Volume), parseVolumeUnit(input.VolumeUnit))
	if err != nil || volume.String() == "0" {
		if err != nil {
			return store.EntryInput{}, fmt.Errorf("volume: %w", err)
		}
		return store.EntryInput{}, ErrZeroVolume
	}
	if input.VehicleMode == "odometer" && input.Distance == "" {
		return store.EntryInput{}, ErrChronology
	}
	if input.Distance != "" {
		_, err = domain.NewDistance(
			domain.RawDecimal(input.Distance), parseDistanceUnit(input.DistanceUnit),
		)
		if err != nil {
			return store.EntryInput{}, fmt.Errorf("distance: %w", err)
		}
	}
	return store.EntryInput{
		ID: entryID, UserID: ownerID, VehicleID: vehicleID, EpochID: input.EpochID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
		VehicleMode: input.VehicleMode, DistanceInput: textPtr(input.Distance),
		DistanceUnit: textPtr(input.DistanceUnit), Volume: textPtr(input.Volume),
		VolumeUnit: textPtr(input.VolumeUnit), UnitPrice: textPtr(input.UnitPrice),
		Currency: textPtr(input.Currency), Notes: textPtr(input.Notes),
	}, nil
}

func parseDistanceUnit(value string) domain.DistanceUnit {
	if value == "mi" {
		return domain.Miles
	}
	return domain.Kilometers
}

func parseVolumeUnit(value string) domain.VolumeUnit {
	switch value {
	case "gal_us":
		return domain.GallonsUS
	case "gal_imp":
		return domain.GallonsImperial
	default:
		return domain.Liters
	}
}

func textPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
