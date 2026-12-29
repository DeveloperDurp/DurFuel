package fuelcalc

import (
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

// Aggregate computes exact totals over valid intervals, separating priced fills by currency.
func Aggregate(intervals []Interval) Totals {
	result := Totals{
		DistanceByCurrency: map[string]domain.Decimal{},
		VolumeByCurrency:   map[string]domain.Decimal{},
		Spend:              map[string]domain.Decimal{},
		PricePerVolume:     map[string]domain.Decimal{},
		CostPerDistance:    map[string]domain.Decimal{},
	}
	for _, interval := range intervals {
		if !interval.Gap.Valid() {
			continue
		}
		result.Distance = result.Distance.Add(interval.Distance)
		result.Volume = result.Volume.Add(interval.Volume)
		for code, purchase := range interval.Purchases {
			result.DistanceByCurrency[code] = result.DistanceByCurrency[code].Add(interval.Distance)
			result.VolumeByCurrency[code] = result.VolumeByCurrency[code].Add(purchase.Volume)
			result.Spend[code] = result.Spend[code].Add(purchase.Spend)
		}
	}
	result.Economy = ratio(result.Distance, result.Volume)
	for code, spend := range result.Spend {
		result.PricePerVolume[code] = ratio(spend, result.VolumeByCurrency[code])
		result.CostPerDistance[code] = ratio(spend, result.DistanceByCurrency[code])
	}
	return result
}

func rolling(intervals []Interval, window time.Duration) []SeriesPoint {
	if window <= 0 {
		return nil
	}
	points := make([]SeriesPoint, 0, len(intervals))
	for _, ending := range intervals {
		if !ending.Gap.Valid() {
			points = append(points, SeriesPoint{At: ending.EndedAt, VehicleID: ending.VehicleID, Gap: ending.Gap})
			continue
		}
		point := SeriesPoint{At: ending.EndedAt, VehicleID: ending.VehicleID}
		windowStart := ending.EndedAt.Add(-window)
		for _, candidate := range intervals {
			withinWindow := !candidate.EndedAt.Before(windowStart) && !candidate.EndedAt.After(ending.EndedAt)
			if candidate.Gap.Valid() && candidate.VehicleID == ending.VehicleID && withinWindow {
				point.Distance = point.Distance.Add(candidate.Distance)
				point.Volume = point.Volume.Add(candidate.Volume)
			}
		}
		point.Economy = ratio(point.Distance, point.Volume)
		points = append(points, point)
	}
	return points
}

func ratio(numerator, denominator domain.Decimal) domain.Decimal {
	value, err := numerator.Div(denominator)
	if err != nil {
		return domain.Decimal{}
	}
	return value
}
