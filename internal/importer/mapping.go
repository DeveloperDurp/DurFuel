package importer

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func entryInput(ownerID uuid.UUID, record csvio.Record) (store.EntryInput, error) {
	vehicleID, err := uuid.Parse(record.VehicleID.String())
	if err != nil {
		return store.EntryInput{}, fmt.Errorf("vehicle id: %w", err)
	}
	var distance, distanceUnit *string
	if record.TrackingMode == csvio.TrackingDistance && record.Distance != nil {
		value := record.Distance.String()
		unit := distanceUnitText(record.Distance.Unit())
		distance, distanceUnit = &value, &unit
	}
	if record.TrackingMode == csvio.TrackingOdometer && record.Odometer != nil {
		value := record.Odometer.String()
		unit := distanceUnitText(record.Odometer.Unit())
		distance, distanceUnit = &value, &unit
	}
	var volume, volumeUnit, price *string
	if record.Volume != nil {
		value, unit := record.Volume.String(), volumeUnitText(record.Volume.Unit())
		volume, volumeUnit = &value, &unit
	}
	if record.UnitPrice != nil {
		value := moneyAmount(record.UnitPrice.String())
		price = &value
	}
	tags, tagErr := normalizeRecordTags(record.Tags)
	if tagErr != nil {
		return store.EntryInput{}, fmt.Errorf("tags: %w", tagErr)
	}
	currency := record.Currency.String()
	notes := record.Notes.String()
	return store.EntryInput{
		ID: uuid.New(), UserID: ownerID, VehicleID: vehicleID,
		OccurredAt: record.Occurrence.Time(), FillStatus: record.Status.String(),
		VehicleMode: record.TrackingMode.String(), DistanceInput: distance,
		DistanceUnit: distanceUnit, Volume: volume, VolumeUnit: volumeUnit,
		UnitPrice: price, Currency: &currency, Notes: &notes, Tags: tags,
	}, nil
}

func normalizeRecordTags(values []csvio.Text) ([]string, error) {
	rawTags := make([]string, 0, len(values))
	for _, tag := range values {
		if trimmed := strings.TrimSpace(tag.String()); trimmed != "" {
			rawTags = append(rawTags, trimmed)
		}
	}
	return fuelentry.NormalizeTags(rawTags)
}

func distanceUnitText(unit domain.DistanceUnit) string {
	if unit == domain.Kilometers {
		return "km"
	}
	return "mi"
}

func volumeUnitText(unit domain.VolumeUnit) string {
	switch unit {
	case domain.Liters:
		return "l"
	case domain.GallonsUS:
		return "gal_us"
	case domain.GallonsImperial:
		return "gal_imp"
	default:
		return ""
	}
}

func moneyAmount(value string) string {
	for index, character := range value {
		if character == ' ' {
			return value[:index]
		}
	}
	return value
}
