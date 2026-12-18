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
	return recompute(entries, vehicleID, mode)
}

func impact(result fuelcalc.Result, occurredAt, now time.Time, warning string) Impact {
	resultImpact := Impact{From: occurredAt, Until: now, Result: &result, Warning: warning}
	for _, interval := range result.Intervals {
		id, err := uuid.Parse(interval.EndingID.String())
		if err != nil {
			continue
		}
		resultImpact.AffectedIntervalIDs = append(resultImpact.AffectedIntervalIDs, id)
		if interval.EndedAt.Before(occurredAt) {
			resultImpact.PrecedingIntervalIDs = append(resultImpact.PrecedingIntervalIDs, id)
			continue
		}
		resultImpact.FollowingIntervalIDs = append(resultImpact.FollowingIntervalIDs, id)
	}
	return resultImpact
}

func recompute(entries []store.StatsInput, vehicleID uuid.UUID, mode fuelcalc.Mode) (fuelcalc.Result, error) {
	parsedVehicleID, err := domain.NewVehicleID(domain.RawID(vehicleID.String()))
	if err != nil {
		return fuelcalc.Result{}, err
	}
	events := make([]fuelcalc.Event, 0, len(entries))
	for _, entry := range entries {
		fillID, fillErr := domain.NewFillID(domain.RawID(entry.ID.String()))
		if fillErr != nil {
			return fuelcalc.Result{}, fillErr
		}
		volume, volumeErr := domain.NewVolume(
			domain.RawDecimal(valueOrZero(entry.Volume)), parseVolumeUnit(valueOrZero(entry.VolumeUnit)),
		)
		if volumeErr != nil {
			return fuelcalc.Result{}, volumeErr
		}
		event := fuelcalc.Event{
			ID: fillID, VehicleID: parsedVehicleID, OccurredOn: entry.OccurredAt,
			Epoch: entry.EpochID.String(), Status: fillStatus(entry.FillStatus),
			Missed: entry.FillStatus == "missed", Volume: volume,
		}
		if entry.DistanceInput != nil && *entry.DistanceInput != "" && entry.DistanceUnit != nil && *entry.DistanceUnit != "" {
			distance, distanceErr := domain.NewDistance(
				domain.RawDecimal(*entry.DistanceInput), parseDistanceUnit(*entry.DistanceUnit),
			)
			if distanceErr != nil {
				return fuelcalc.Result{}, distanceErr
			}
			if mode == fuelcalc.Odometer {
				event.Odometer = distance
			} else {
				event.TripDistance = distance
			}
		}
		if entry.UnitPrice != nil && *entry.UnitPrice != "" && entry.Currency != nil && *entry.Currency != "" {
			currency, currencyErr := domain.NewCurrency(domain.RawCurrency(*entry.Currency))
			if currencyErr != nil {
				return fuelcalc.Result{}, currencyErr
			}
			total, totalErr := domain.NewMoney(domain.RawDecimal(*entry.UnitPrice), currency)
			if totalErr != nil {
				return fuelcalc.Result{}, totalErr
			}
			event.Total = total
		}
		events = append(events, event)
	}
	return fuelcalc.Recompute(events, fuelcalc.Config{Mode: mode})
}

func fillStatus(value string) domain.FillStatus {
	if value == "partial" {
		return domain.NewPartialFill()
	}
	return domain.NewFullFill()
}

func valueOrZero(value *string) string {
	if value == nil || *value == "" {
		return "0"
	}
	return *value
}
