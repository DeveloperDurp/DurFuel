package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
)

func parseForm(request *http.Request, _ uuid.UUID) (ui.FuelFormValues, fuelentry.Input, error) {
	if err := request.ParseForm(); err != nil {
		return ui.FuelFormValues{}, fuelentry.Input{}, fmt.Errorf("form: %w", err)
	}
	form := ui.FuelFormValues{
		OccurredAt:       request.FormValue("occurred_at"),
		Distance:         request.FormValue("distance"),
		DistanceUnit:     request.FormValue("distance_unit"),
		Volume:           request.FormValue("volume"),
		VolumeUnit:       request.FormValue("volume_unit"),
		UnitPrice:        request.FormValue("unit_price"),
		Currency:         request.FormValue("currency"),
		Tags:             request.FormValue("tags"),
		Notes:            request.FormValue("notes"),
		FillStatus:       request.FormValue("fill_status"),
		VehicleMode:      request.FormValue("vehicle_mode"),
		ConfirmDuplicate: request.FormValue("confirm_duplicate") == "true",
	}
	when, err := time.Parse("2006-01-02T15:04", form.OccurredAt)
	if err != nil {
		return form, fuelentry.Input{}, errors.New("occurred_at: enter a valid date and time")
	}
	tags, err := fuelentry.ParseTagInput(form.Tags)
	if err != nil {
		return form, fuelentry.Input{}, err
	}
	if form.FillStatus == "" {
		form.FillStatus = "full"
	}
	if form.VehicleMode == "" {
		form.VehicleMode = "odometer"
	}
	if form.VolumeUnit == "" {
		form.VolumeUnit = "l"
	}
	if form.DistanceUnit == "" {
		form.DistanceUnit = "km"
	}
	return form, fuelentry.Input{
		OccurredAt:       when.UTC(),
		Distance:         strings.TrimSpace(form.Distance),
		DistanceUnit:     form.DistanceUnit,
		Volume:           strings.TrimSpace(form.Volume),
		VolumeUnit:       form.VolumeUnit,
		UnitPrice:        strings.TrimSpace(form.UnitPrice),
		Currency:         form.Currency,
		Tags:             tags,
		Notes:            strings.TrimSpace(form.Notes),
		FillStatus:       form.FillStatus,
		VehicleMode:      form.VehicleMode,
		ConfirmDuplicate: form.ConfirmDuplicate,
	}, nil
}

func formFromEntry(entry *fuelentry.Entry) ui.FuelFormValues {
	return ui.FuelFormValues{
		OccurredAt:   entry.OccurredAt.Format("2006-01-02T15:04"),
		Distance:     ui.PtrString(entry.DistanceInput),
		DistanceUnit: ui.PtrString(entry.DistanceUnit),
		Volume:       ui.PtrString(entry.Volume),
		VolumeUnit:   ui.PtrString(entry.VolumeUnit),
		UnitPrice:    ui.PtrString(entry.UnitPrice),
		Currency:     ui.PtrString(entry.Currency),
		Tags:         ui.FormatTagInput(entry.Tags),
		Notes:        ui.PtrString(entry.Notes),
		FillStatus:   entry.FillStatus,
		VehicleMode:  entry.VehicleMode,
	}
}
