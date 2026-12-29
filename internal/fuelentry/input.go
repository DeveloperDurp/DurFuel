package fuelentry

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func parseInput(ownerID, vehicleID, entryID uuid.UUID, input Input) (store.EntryInput, error) {
	tags, err := NormalizeTags(input.Tags)
	if err != nil {
		return store.EntryInput{}, err
	}
	parsed := store.EntryInput{
		ID: entryID, UserID: ownerID, VehicleID: vehicleID, EpochID: input.EpochID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode,
		Notes: textPtr(input.Notes), Tags: tags,
	}
	switch input.FillStatus {
	case "missed":
		if input.Volume != "" || input.UnitPrice != "" || input.Currency != "" {
			return store.EntryInput{}, ErrMissedVolume
		}
		if input.VolumeUnit != "" {
			if _, unitErr := domain.NewVolumeUnit(domain.RawUnit(input.VolumeUnit)); unitErr != nil {
				return store.EntryInput{}, fmt.Errorf("%w: %w", ErrInvalidInput, unitErr)
			}
		}
	case "full", "partial":
		if err = parsePurchase(&parsed, input); err != nil {
			return store.EntryInput{}, err
		}
	default:
		return store.EntryInput{}, ErrInvalidInput
	}
	if err = parseDistance(&parsed, input); err != nil {
		return store.EntryInput{}, err
	}
	return parsed, nil
}

func parseDistance(parsed *store.EntryInput, input Input) error {
	if input.VehicleMode == "odometer" && input.Distance == "" {
		return ErrChronology
	}
	hasDistance := input.VehicleMode != "none" && input.Distance != ""
	if !hasDistance && input.DistanceUnit == "" {
		return nil
	}
	rawUnit := strings.ToLower(strings.TrimSpace(input.DistanceUnit))
	unit, err := domain.NewDistanceUnit(domain.RawUnit(rawUnit))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	if !hasDistance {
		return nil
	}
	distance, err := domain.NewDistance(domain.RawDecimal(input.Distance), unit)
	if err != nil {
		return fmt.Errorf("%w: distance: %w", ErrInvalidInput, err)
	}
	if input.VehicleMode == "odometer" && distance.Value().IsZero() {
		return ErrChronology
	}
	parsed.DistanceInput, parsed.DistanceUnit = textPtr(input.Distance), textPtr(unit.String())
	return nil
}

func parsePurchase(parsed *store.EntryInput, input Input) error {
	if input.Volume == "" {
		return ErrZeroVolume
	}
	unit, err := domain.NewVolumeUnit(domain.RawUnit(input.VolumeUnit))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	volume, err := domain.NewVolume(domain.RawDecimal(input.Volume), unit)
	if err != nil {
		return fmt.Errorf("%w: volume: %w", ErrInvalidInput, err)
	}
	if volume.Value().IsZero() {
		return ErrZeroVolume
	}
	parsed.Volume, parsed.VolumeUnit = textPtr(input.Volume), textPtr(unit.String())
	if (input.UnitPrice == "") != (input.Currency == "") {
		return ErrPriceCurrencyPair
	}
	if input.UnitPrice != "" {
		price, priceErr := parsePrice(input.UnitPrice, input.Currency)
		if priceErr != nil {
			return fmt.Errorf("%w: unit price: %w", ErrInvalidInput, priceErr)
		}
		parsed.UnitPrice, parsed.Currency = textPtr(input.UnitPrice), textPtr(price.Currency().String())
	}
	return nil
}

func parsePrice(raw, code string) (domain.Money, error) {
	currency, err := domain.NewCurrency(domain.RawCurrency(code))
	if err != nil {
		return domain.Money{}, err
	}
	return domain.NewMoney(domain.RawDecimal(raw), currency)
}

func textPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
