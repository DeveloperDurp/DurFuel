package fuelentry

import (
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func parseInput(ownerID, vehicleID, entryID uuid.UUID, input Input) (store.EntryInput, error) {
	tags, tagErr := NormalizeTags(input.Tags)
	if tagErr != nil {
		return store.EntryInput{}, tagErr
	}
	if input.FillStatus == "missed" {
		if input.Volume != "" || input.UnitPrice != "" || input.Currency != "" {
			return store.EntryInput{}, ErrMissedVolume
		}
		if input.VehicleMode == "odometer" && input.Distance == "" {
			return store.EntryInput{}, ErrChronology
		}
		var distancePtr, distanceUnitPtr *string
		if input.VehicleMode != "none" && input.Distance != "" {
			distance, err := domain.NewDistance(
				domain.RawDecimal(input.Distance), parseDistanceUnit(input.DistanceUnit),
			)
			if err != nil {
				return store.EntryInput{}, fmt.Errorf("%w: distance: %w", ErrInvalidInput, err)
			}
			if input.VehicleMode == "odometer" && distance.String() == "0" {
				return store.EntryInput{}, ErrChronology
			}
			distancePtr = textPtr(input.Distance)
			distanceUnitPtr = textPtr(canonicalDistanceUnit(input.DistanceUnit))
		}
		return store.EntryInput{
			ID: entryID, UserID: ownerID, VehicleID: vehicleID, EpochID: input.EpochID,
			OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
			VehicleMode: input.VehicleMode, DistanceInput: distancePtr,
			DistanceUnit: distanceUnitPtr, Notes: textPtr(input.Notes), Tags: tags,
		}, nil
	}
	if input.Volume == "" {
		return store.EntryInput{}, ErrZeroVolume
	}
	volume, err := domain.NewVolume(domain.RawDecimal(input.Volume), parseVolumeUnit(input.VolumeUnit))
	if err != nil || volume.String() == "0" {
		if err != nil {
			return store.EntryInput{}, fmt.Errorf("%w: volume: %w", ErrInvalidInput, err)
		}
		return store.EntryInput{}, ErrZeroVolume
	}
	if input.VehicleMode == "odometer" && input.Distance == "" {
		return store.EntryInput{}, ErrChronology
	}
	if input.Distance != "" {
		distance, distErr := domain.NewDistance(
			domain.RawDecimal(input.Distance), parseDistanceUnit(input.DistanceUnit),
		)
		if distErr != nil {
			return store.EntryInput{}, fmt.Errorf("%w: distance: %w", ErrInvalidInput, distErr)
		}
		if input.VehicleMode == "odometer" && distance.String() == "0" {
			return store.EntryInput{}, ErrChronology
		}
	}
	if (input.UnitPrice == "") != (input.Currency == "") {
		return store.EntryInput{}, ErrPriceCurrencyPair
	}
	if input.UnitPrice != "" {
		currency, curErr := domain.NewCurrency(domain.RawCurrency(input.Currency))
		if curErr != nil {
			return store.EntryInput{}, fmt.Errorf("%w: currency: %w", ErrInvalidInput, curErr)
		}
		if _, priceErr := domain.NewMoney(domain.RawDecimal(input.UnitPrice), currency); priceErr != nil {
			return store.EntryInput{}, fmt.Errorf("%w: unit price: %w", ErrInvalidInput, priceErr)
		}
	}
	return store.EntryInput{
		ID: entryID, UserID: ownerID, VehicleID: vehicleID, EpochID: input.EpochID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
		VehicleMode: input.VehicleMode, DistanceInput: textPtr(input.Distance),
		DistanceUnit: textPtr(input.DistanceUnit), Volume: textPtr(input.Volume),
		VolumeUnit: textPtr(input.VolumeUnit), UnitPrice: textPtr(input.UnitPrice),
		Currency: textPtr(input.Currency), Notes: textPtr(input.Notes), Tags: tags,
	}, nil
}

func canonicalDistanceUnit(value string) string {
	if value == "mi" {
		return "mi"
	}
	return "km"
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
