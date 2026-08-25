package fuelcalc

import (
	"math/big"
	"sort"
	"strings"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

// Recompute derives every projection from an immutable copy of authoritative history.
func Recompute(events []Event, config Config) (Result, error) {
	ordered := append([]Event(nil), events...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].OccurredOn.Equal(ordered[j].OccurredOn) {
			return ordered[i].ID.String() < ordered[j].ID.String()
		}
		return ordered[i].OccurredOn.Before(ordered[j].OccurredOn)
	})
	result := Result{Intervals: make([]Interval, 0, len(ordered))}
	calculator := historyCalculator{}
	for _, event := range ordered {
		result.Intervals = append(result.Intervals, calculator.process(event, config.Mode))
	}
	result.Totals = totals(result.Intervals)
	result.Rolling = rolling(result.Intervals, config.RollingWindow)
	result.Periods = periods(result.Intervals, config.Period)
	return result, nil
}

type historyCalculator struct { //nolint:govet // state fields are grouped by calculation role.
	anchor              Event
	accumulated         Decimal
	accumulatedTrip     Decimal
	tripDistanceMissing bool
	validAnchor         bool
	chainBroken         bool
}

func (calculator *historyCalculator) process(event Event, mode Mode) Interval {
	interval := Interval{
		EndingID: event.ID, VehicleID: event.VehicleID, EndedAt: event.OccurredOn,
		Currency: event.Total.Currency(),
	}
	volume := decimalOf(event.Volume)
	if event.Missed {
		calculator.chainBroken = true
		return intervalWithGap(interval, GapMissedMarker)
	}
	calculator.accumulated = calculator.accumulated.add(volume)
	if mode == Trip {
		tripDistance, err := tripDistanceOf(event.TripDistance)
		calculator.tripDistanceMissing = calculator.tripDistanceMissing || err != nil
		calculator.accumulatedTrip = calculator.accumulatedTrip.add(tripDistance)
	}
	if !isFull(event.Status) {
		return intervalWithGap(interval, GapPartialTail)
	}
	if !calculator.validAnchor || calculator.chainBroken {
		reason := GapFirstBaseline
		if calculator.chainBroken {
			reason = GapMissedMarker
		}
		calculator.reset(event)
		return intervalWithGap(interval, reason)
	}
	if event.VehicleID.String() != calculator.anchor.VehicleID.String() {
		calculator.reset(event)
		return intervalWithGap(interval, GapVehicleBoundary)
	}
	if event.Epoch != calculator.anchor.Epoch {
		calculator.reset(event)
		return intervalWithGap(interval, GapEpochBoundary)
	}
	gap := GapReason("")
	if calculator.tripDistanceMissing {
		gap = GapMissingDistance
	}
	distance := zero()
	if gap == "" {
		distance, gap = intervalDistance(calculator.anchor, event, mode, calculator.accumulatedTrip)
	}
	if gap != "" {
		calculator.reset(event)
		return intervalWithGap(interval, gap)
	}
	interval.StartedAt = calculator.anchor.OccurredOn
	interval.Distance, interval.Volume = distance, calculator.accumulated
	if calculator.accumulated.IsZero() {
		calculator.reset(event)
		return intervalWithGap(interval, GapZeroVolume)
	}
	interval.Spend = moneyAmount(event.Total)
	interval.Economy = ratio(distance, calculator.accumulated)
	calculator.reset(event)
	return interval
}

func (calculator *historyCalculator) reset(event Event) {
	calculator.anchor = event
	calculator.validAnchor = true
	calculator.chainBroken = false
	calculator.accumulated, calculator.accumulatedTrip = zero(), zero()
	calculator.tripDistanceMissing = false
}

func intervalDistance(previous, current Event, mode Mode, tripDistance Decimal) (Decimal, GapReason) {
	if mode == Trip {
		return tripDistance, zeroDistance(tripDistance)
	}
	if previous.Odometer.Unit() == 0 {
		return zero(), GapMissingDistance
	}
	if current.Odometer.Unit() == 0 {
		return zero(), GapMissingDistance
	}
	previousOdometer := canonicalDistance(previous.Odometer)
	currentOdometer := canonicalDistance(current.Odometer)
	before, after := previousOdometer, currentOdometer
	if before.IsZero() || after.IsZero() {
		return zero(), GapMissingDistance
	}
	distance := Decimal{rat: new(big.Rat).Sub(after.rat, before.rat)}
	if distance.rat.Sign() < 0 {
		return zero(), GapOdometerRollback
	}
	return distance, zeroDistance(distance)
}

func zeroDistance(value Decimal) GapReason {
	if value.IsZero() {
		return GapZeroDistance
	}
	return ""
}

func intervalWithGap(interval Interval, reason GapReason) Interval {
	interval.Gap = Gap{Reason: reason}
	return interval
}
func isFull(status domain.FillStatus) bool { _, ok := status.(domain.FullFill); return ok }
func decimalOf(value domain.Volume) Decimal {
	amount := parse(value.String())
	switch value.Unit() {
	case domain.Liters:
		return amount
	case domain.GallonsUS:
		return amount.mul(parse("3.785411784"))
	case domain.GallonsImperial:
		return amount.mul(parse("4.54609"))
	default:
		return zero()
	}
}

func canonicalDistance(value domain.Distance) Decimal {
	amount := parse(value.String())
	switch value.Unit() {
	case domain.Kilometers:
		return amount
	case domain.Miles:
		return amount.mul(parse("1.609344"))
	default:
		return zero()
	}
}

func tripDistanceOf(value domain.Distance) (Decimal, error) {
	if value.Unit() == 0 {
		return zero(), domain.ErrInvalidUnit
	}
	return canonicalDistance(value), nil
}

func parse(raw string) Decimal {
	rat, ok := new(big.Rat).SetString(raw)
	if !ok {
		return zero()
	}
	return Decimal{rat: rat}
}

func moneyAmount(value domain.Money) Decimal { return parse(strings.Fields(value.String())[0]) }
