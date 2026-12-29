package fuelcalc

import (
	"cmp"
	"sort"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

// Recompute derives projections from an immutable copy of authoritative history.
// Invalid intervals are labeled as gaps. Keep the error return for statistics callers.
func Recompute(events []Event, config Config) (Result, error) {
	ordered := append([]Event(nil), events...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].OccurredOn.Equal(ordered[j].OccurredOn) {
			return ordered[i].ID.String() < ordered[j].ID.String()
		}
		return ordered[i].OccurredOn.Before(ordered[j].OccurredOn)
	})
	result := Result{Intervals: make([]Interval, 0, len(ordered))}
	calculators := make(map[domain.VehicleID]*historyCalculator)
	for _, event := range ordered {
		if !config.Until.IsZero() && !event.OccurredOn.Before(config.Until) {
			break
		}
		calculator := calculators[event.VehicleID]
		if calculator == nil {
			calculator = &historyCalculator{baseline: GapFirstBaseline}
			if len(calculators) > 0 {
				calculator.baseline = GapVehicleBoundary
			}
			calculators[event.VehicleID] = calculator
		}
		// Predecessors establish the baseline, but only in-range endings contribute to aggregates.
		interval := calculator.process(event, cmp.Or(event.Mode, config.Mode))
		if config.From.IsZero() || !event.OccurredOn.Before(config.From) {
			result.Intervals = append(result.Intervals, interval)
		}
	}
	result.Totals = Aggregate(result.Intervals)
	result.Rolling = rolling(result.Intervals, config.RollingWindow)
	return result, nil
}

type historyCalculator struct { //nolint:govet // state fields are grouped by calculation role.
	anchor              Event
	accumulated         domain.Decimal
	accumulatedTrip     domain.Decimal
	purchases           map[string]Purchase
	baseline            GapReason
	tripDistanceMissing bool
}

func (calculator *historyCalculator) process(event Event, mode Mode) Interval {
	interval := Interval{
		EndingID: event.ID, VehicleID: event.VehicleID, EndedAt: event.OccurredOn,
	}

	if event.Missed {
		*calculator = historyCalculator{baseline: GapMissedMarker}
		return intervalWithGap(interval, GapMissedMarker)
	}
	if calculator.baseline == "" && event.Epoch != calculator.anchor.Epoch {
		*calculator = historyCalculator{baseline: GapEpochBoundary}
	}
	_, full := event.Status.(domain.FullFill)
	if full {
		defer calculator.reset(event)
		if calculator.baseline != "" {
			return intervalWithGap(interval, calculator.baseline)
		}
	} else if calculator.baseline != "" {
		return intervalWithGap(interval, GapPartialTail)
	}
	volume, err := event.Volume.ConvertTo(domain.Liters)
	if err != nil {
		return intervalWithGap(interval, GapZeroVolume)
	}
	calculator.accumulated = calculator.accumulated.Add(volume.Value())
	if code := event.Total.Currency().String(); code != "" {
		if calculator.purchases == nil {
			calculator.purchases = make(map[string]Purchase)
		}
		purchase := calculator.purchases[code]
		purchase.Spend = purchase.Spend.Add(event.Total.Amount())
		purchase.Volume = purchase.Volume.Add(volume.Value())
		calculator.purchases[code] = purchase
	}
	if mode == Trip {
		tripDistance, distanceErr := event.TripDistance.ConvertTo(domain.Kilometers)
		if distanceErr != nil || event.TripDistance.Unit() == 0 {
			calculator.tripDistanceMissing = true
		}
		calculator.accumulatedTrip = calculator.accumulatedTrip.Add(tripDistance.Value())
	}
	if !full {
		return intervalWithGap(interval, GapPartialTail)
	}
	if calculator.tripDistanceMissing {
		return intervalWithGap(interval, GapMissingDistance)
	}
	distance, gap := intervalDistance(calculator.anchor, event, mode, calculator.accumulatedTrip)
	if gap != "" {
		return intervalWithGap(interval, gap)
	}
	interval.StartedAt = calculator.anchor.OccurredOn
	interval.Distance, interval.Volume = distance, calculator.accumulated
	if calculator.accumulated.IsZero() {
		return intervalWithGap(interval, GapZeroVolume)
	}
	interval.Purchases = calculator.purchases
	interval.Economy = ratio(distance, calculator.accumulated)
	return interval
}

func (calculator *historyCalculator) reset(event Event) {
	*calculator = historyCalculator{anchor: event}
}

func intervalDistance(previous, current Event, mode Mode, tripDistance domain.Decimal) (domain.Decimal, GapReason) {
	if mode == Trip {
		return tripDistance, zeroDistance(tripDistance)
	}
	before, beforeErr := previous.Odometer.ConvertTo(domain.Kilometers)
	after, afterErr := current.Odometer.ConvertTo(domain.Kilometers)
	if beforeErr != nil || afterErr != nil || before.Value().IsZero() || after.Value().IsZero() {
		return domain.Decimal{}, GapMissingDistance
	}
	distance := after.Value().Sub(before.Value())
	if distance.Sign() < 0 {
		return domain.Decimal{}, GapOdometerRollback
	}
	return distance, zeroDistance(distance)
}

func zeroDistance(value domain.Decimal) GapReason {
	if value.IsZero() {
		return GapZeroDistance
	}
	return ""
}

func intervalWithGap(interval Interval, reason GapReason) Interval {
	interval.Gap = Gap{Reason: reason}
	return interval
}
