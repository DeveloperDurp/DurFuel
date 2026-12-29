package importer

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func entryInput(record csvio.Record, row int) (store.EntryInput, error) {
	vehicleID, err := uuid.Parse(record.VehicleID.String())
	if err != nil {
		return store.EntryInput{}, &csvio.RowError{Row: row, Field: "vehicle_id", Code: "invalid_value", Err: err}
	}
	nonempty := slices.DeleteFunc(record.Tags, func(tag string) bool { return strings.TrimSpace(tag) == "" })
	tags, err := fuelentry.NormalizeTags(nonempty)
	if err != nil {
		return store.EntryInput{}, &csvio.RowError{Row: row, Field: "tags", Code: "invalid_tags", Err: err}
	}
	input := store.EntryInput{
		VehicleID: vehicleID, OccurredAt: record.Occurrence.Time(), FillStatus: record.Status.String(),
		VehicleMode: record.TrackingMode.String(), Notes: &record.Notes, Tags: tags,
	}
	measurement := record.Odometer
	if record.TrackingMode == csvio.TrackingDistance {
		input.VehicleMode = "trip"
		measurement = record.Distance
	}
	if measurement != nil {
		value, unit := measurement.String(), measurement.Unit().String()
		input.DistanceInput, input.DistanceUnit = &value, &unit
	}
	if record.Volume != nil {
		value, unit := record.Volume.String(), record.Volume.Unit().String()
		input.Volume, input.VolumeUnit = &value, &unit
	}
	if record.UnitPrice != nil {
		amount, _, _ := strings.Cut(record.UnitPrice.String(), " ")
		currency := record.Currency.String()
		input.UnitPrice, input.Currency = &amount, &currency
	}
	return input, nil
}
