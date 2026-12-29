package fuelentry

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func (s *Service) recomputeAffected(
	ctx context.Context, ownerID, vehicleID uuid.UUID, rawMode string,
) (fuelcalc.Result, error) {
	entries, err := s.repository.ListStatsInputs(
		ctx, ownerID, vehicleID, time.Time{},
		time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		return fuelcalc.Result{}, err
	}
	mode := fuelcalc.Odometer
	if rawMode == "trip" {
		mode = fuelcalc.Trip
	}
	events, err := EventsFromEntries(entries)
	if err != nil {
		return fuelcalc.Result{}, err
	}
	return fuelcalc.Recompute(events, fuelcalc.Config{Mode: mode})
}

func impact(result fuelcalc.Result, now time.Time) Impact {
	change := Impact{Until: now, Result: &result}
	for _, interval := range result.Intervals {
		id, err := uuid.Parse(interval.EndingID.String())
		if err == nil {
			change.AffectedIntervalIDs = append(change.AffectedIntervalIDs, id)
		}
	}
	return change
}

// EventsFromEntries converts stored measurements and per-unit prices without rounding.
func EventsFromEntries(entries []store.StatsInput) ([]fuelcalc.Event, error) {
	events := make([]fuelcalc.Event, len(entries))
	for i, entry := range entries {
		event, err := eventFromEntry(entry)
		if err != nil {
			return nil, err
		}
		events[i] = event
	}
	return events, nil
}

func eventFromEntry(entry store.StatsInput) (fuelcalc.Event, error) {
	vehicleID, err := domain.NewVehicleID(domain.RawID(entry.VehicleID.String()))
	if err != nil {
		return fuelcalc.Event{}, err
	}
	id, err := domain.NewFillID(domain.RawID(entry.ID.String()))
	if err != nil {
		return fuelcalc.Event{}, err
	}
	event := fuelcalc.Event{
		ID: id, VehicleID: vehicleID, OccurredOn: entry.OccurredAt,
		Epoch: entry.EpochID.String(), Status: domain.FullFill{}, Missed: entry.FillStatus == "missed",
	}
	if entry.FillStatus == "partial" {
		event.Status = domain.PartialFill{}
	}
	switch entry.VehicleMode {
	case "trip":
		event.Mode = fuelcalc.Trip
	case "odometer":
		event.Mode = fuelcalc.Odometer
	}
	if entry.DistanceInput != nil && *entry.DistanceInput != "" {
		distance, distErr := storedDistance(*entry.DistanceInput, valueOr(entry.DistanceUnit, ""))
		if distErr != nil {
			return fuelcalc.Event{}, distErr
		}
		if event.Mode == fuelcalc.Trip {
			event.TripDistance = distance
		} else {
			event.Odometer = distance
		}
	}
	unit, err := domain.NewVolumeUnit(domain.RawUnit(valueOr(entry.VolumeUnit, "l")))
	if err != nil {
		return fuelcalc.Event{}, err
	}
	event.Volume, err = domain.NewVolume(domain.RawDecimal(valueOr(entry.Volume, "0")), unit)
	if err != nil {
		return fuelcalc.Event{}, err
	}
	if entry.UnitPrice != nil && *entry.UnitPrice != "" {
		price, priceErr := parsePrice(*entry.UnitPrice, valueOr(entry.Currency, ""))
		if priceErr != nil {
			return fuelcalc.Event{}, priceErr
		}
		event.Total = price.Mul(event.Volume.Value())
	}
	return event, nil
}

func valueOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}
