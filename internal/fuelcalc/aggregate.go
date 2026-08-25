package fuelcalc

import (
	"sort"
	"time"
)

func totals(intervals []Interval) Totals {
	result := Totals{
		DistanceByCurrency: map[string]Decimal{},
		VolumeByCurrency:   map[string]Decimal{},
		Spend:              map[string]Decimal{},
		PricePerVolume:     map[string]Decimal{},
		CostPerDistance:    map[string]Decimal{},
	}
	for _, interval := range intervals {
		if !interval.Gap.Valid() {
			continue
		}
		result.Distance = result.Distance.add(interval.Distance)
		result.Volume = result.Volume.add(interval.Volume)
		code := interval.Currency.String()
		result.DistanceByCurrency[code] = result.DistanceByCurrency[code].add(interval.Distance)
		result.VolumeByCurrency[code] = result.VolumeByCurrency[code].add(interval.Volume)
		result.Spend[code] = result.Spend[code].add(interval.Spend)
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
	points := make([]SeriesPoint, 0)
	for _, ending := range intervals {
		if !ending.Gap.Valid() {
			points = append(points, SeriesPoint{At: ending.EndedAt, VehicleID: ending.VehicleID, Gap: ending.Gap})
			continue
		}
		point := SeriesPoint{At: ending.EndedAt, VehicleID: ending.VehicleID}
		for _, candidate := range intervals {
			windowStart := ending.EndedAt.Add(-window)
			withinWindow := !candidate.EndedAt.Before(windowStart) && !candidate.EndedAt.After(ending.EndedAt)
			if candidate.Gap.Valid() && candidate.VehicleID.String() == ending.VehicleID.String() && withinWindow {
				point.Distance = point.Distance.add(candidate.Distance)
				point.Volume = point.Volume.add(candidate.Volume)
			}
		}
		point.Economy = ratio(point.Distance, point.Volume)
		points = append(points, point)
	}
	return points
}

func periods(intervals []Interval, period time.Duration) []PeriodBucket {
	if period <= 0 {
		return nil
	}
	byStart := map[time.Time]PeriodBucket{}
	for _, interval := range intervals {
		if !interval.Gap.Valid() {
			continue
		}
		start := interval.EndedAt.UTC().Truncate(period)
		bucket := byStart[start]
		if bucket.Start.IsZero() {
			bucket = PeriodBucket{Start: start, Spend: map[string]Decimal{}}
		}
		bucket.Distance = bucket.Distance.add(interval.Distance)
		bucket.Volume = bucket.Volume.add(interval.Volume)
		code := interval.Currency.String()
		bucket.Spend[code] = bucket.Spend[code].add(interval.Spend)
		bucket.Economy = ratio(bucket.Distance, bucket.Volume)
		byStart[start] = bucket
	}
	result := make([]PeriodBucket, 0, len(byStart))
	for _, bucket := range byStart {
		result = append(result, bucket)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Start.Before(result[j].Start) })
	return result
}
