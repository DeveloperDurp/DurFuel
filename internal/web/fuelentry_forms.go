package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
)

type formValues struct {
	OccurredAt       string
	Distance         string
	DistanceUnit     string
	Volume           string
	VolumeUnit       string
	UnitPrice        string
	Currency         string
	Notes            string
	FillStatus       string
	VehicleMode      string
	ConfirmDuplicate bool
}

type pageData struct {
	Entry     *fuelentry.Entry
	Impact    *fuelentry.Impact
	Title     string
	Token     string
	Status    string
	Mode      string
	Flash     string
	Error     string
	Next      string
	Form      formValues
	Entries   []fuelentry.Entry
	VehicleID uuid.UUID
}

func parseForm(request *http.Request, _ uuid.UUID) (formValues, fuelentry.Input, error) {
	if err := request.ParseForm(); err != nil {
		return formValues{}, fuelentry.Input{}, fmt.Errorf("form: %w", err)
	}
	form := formValues{
		OccurredAt:       request.FormValue("occurred_at"),
		Distance:         request.FormValue("distance"),
		DistanceUnit:     request.FormValue("distance_unit"),
		Volume:           request.FormValue("volume"),
		VolumeUnit:       request.FormValue("volume_unit"),
		UnitPrice:        request.FormValue("unit_price"),
		Currency:         request.FormValue("currency"),
		Notes:            request.FormValue("notes"),
		FillStatus:       request.FormValue("fill_status"),
		VehicleMode:      request.FormValue("vehicle_mode"),
		ConfirmDuplicate: request.FormValue("confirm_duplicate") == "true",
	}
	when, err := time.Parse("2006-01-02T15:04", form.OccurredAt)
	if err != nil {
		return form, fuelentry.Input{}, errors.New("occurred_at: enter a valid date and time")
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
		Notes:            strings.TrimSpace(form.Notes),
		FillStatus:       form.FillStatus,
		VehicleMode:      form.VehicleMode,
		ConfirmDuplicate: form.ConfirmDuplicate,
	}, nil
}

func formFromEntry(entry *fuelentry.Entry) formValues {
	return formValues{
		OccurredAt:   entry.OccurredAt.Format("2006-01-02T15:04"),
		Distance:     value(entry.DistanceInput),
		DistanceUnit: value(entry.DistanceUnit),
		Volume:       value(entry.Volume),
		VolumeUnit:   value(entry.VolumeUnit),
		UnitPrice:    value(entry.UnitPrice),
		Currency:     value(entry.Currency),
		Notes:        value(entry.Notes),
		FillStatus:   entry.FillStatus, VehicleMode: entry.VehicleMode,
	}
}

func value(raw *string) string {
	if raw == nil {
		return ""
	}
	return *raw
}
