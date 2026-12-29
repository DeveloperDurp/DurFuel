package statistics

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
)

// Service computes reports from authoritative persisted entries.
type Service struct{ repository Repository }

// NewService constructs a statistics service.
func NewService(repository Repository) *Service { return &Service{repository: repository} }

// Report computes one bounded owner-scoped report.
func (s *Service) Report(ctx context.Context, request Request) (Report, error) {
	if request.Until.IsZero() || !request.From.Before(request.Until) {
		return Report{}, ErrInvalidRange
	}
	entries, err := s.repository.ListStatsInputs(ctx, request.OwnerID, request.VehicleID, request.From, request.Until)
	if err != nil {
		return Report{}, err
	}
	events, err := fuelentry.EventsFromEntries(entries)
	if err != nil {
		return Report{}, err
	}
	mode := fuelcalc.Odometer
	if request.Mode == ModeTrip {
		mode = fuelcalc.Trip
	}
	result, err := fuelcalc.Recompute(events, fuelcalc.Config{
		Mode: mode, RollingWindow: request.RollingWindow, From: request.From, Until: request.Until,
	})
	if err != nil {
		return Report{}, err
	}
	request.Location = cmp.Or(request.Location, time.UTC)
	return project(result, events, request), nil
}

func project(result fuelcalc.Result, events []fuelcalc.Event, request Request) Report {
	u := unitsFor(request)
	report := Report{
		Summary:  u.summary(result.Totals),
		Chart:    ChartSeries{Points: make([]Point, 0, len(result.Intervals))},
		Rolling:  make([]Point, 0, len(result.Rolling)),
		Odometer: make([]Point, 0, len(result.Intervals)),
		Gaps:     make([]string, 0),
	}
	byMonth := map[string][]fuelcalc.Interval{}
	for _, interval := range result.Intervals {
		at := interval.EndedAt.In(request.Location)
		point := Point{
			At: interval.EndedAt, Label: at.Format(time.DateOnly), Gap: string(interval.Gap.Reason),
			Distance: u.display(interval.Distance.Rat(), u.km), Fuel: u.display(interval.Volume.Rat(), u.litres),
			Value: u.format(u.economy(interval.Economy.Rat())),
		}
		if interval.Gap.Valid() {
			report.Summary.FuelUpCount++
			month := at.Format("2006-01")
			byMonth[month] = append(byMonth[month], interval)
		} else if !slices.Contains(report.Gaps, point.Gap) {
			report.Gaps = append(report.Gaps, point.Gap)
		}
		report.Chart.Points = append(report.Chart.Points, point)
	}
	report.Months = u.months(byMonth, request.Location)
	for _, point := range result.Rolling {
		report.Rolling = append(report.Rolling, Point{
			At: point.At, Label: point.At.In(request.Location).Format(time.DateOnly), Gap: string(point.Gap.Reason),
			Value:    u.format(u.economy(point.Economy.Rat())),
			Distance: u.display(point.Distance.Rat(), u.km), Fuel: u.display(point.Volume.Rat(), u.litres),
		})
	}
	for _, event := range events {
		at := event.OccurredOn
		if event.Odometer.Unit() == 0 || at.Before(request.From) || !at.Before(request.Until) {
			continue
		}
		value := event.Odometer.Value().Rat()
		if event.Odometer.Unit() == domain.Miles {
			value.Mul(value, kmPerMile)
		}
		report.Odometer = append(report.Odometer, Point{
			At: at, Label: at.In(request.Location).Format(time.DateOnly), Value: u.display(value, u.km),
		})
	}
	return report
}

func (u displayUnits) summary(totals fuelcalc.Totals) Summary {
	spend := make(map[string]CurrencySummary, len(totals.Spend))
	for currency, value := range totals.Spend {
		spend[currency] = CurrencySummary{
			Spend:           u.format(value.Rat()),
			AveragePrice:    u.format(new(big.Rat).Mul(totals.PricePerVolume[currency].Rat(), u.litres)),
			CostPerDistance: u.format(new(big.Rat).Mul(totals.CostPerDistance[currency].Rat(), u.km)),
		}
	}
	return Summary{
		AverageEconomy: u.format(u.economy(totals.Economy.Rat())),
		Distance:       u.display(totals.Distance.Rat(), u.km),
		Fuel:           u.display(totals.Volume.Rat(), u.litres), Spend: spend,
	}
}

func (u displayUnits) months(byMonth map[string][]fuelcalc.Interval, location *time.Location) []MonthBucket {
	result := make([]MonthBucket, 0, len(byMonth))
	for label, intervals := range byMonth {
		totals := fuelcalc.Aggregate(intervals)
		bucket := MonthBucket{
			Label: label, Spend: make(map[string]string, len(totals.Spend)),
			Distance: u.display(totals.Distance.Rat(), u.km), Fuel: u.display(totals.Volume.Rat(), u.litres),
			Economy: u.format(u.economy(totals.Economy.Rat())),
		}
		for code, value := range totals.Spend {
			bucket.Spend[code] = u.format(value.Rat())
		}
		for _, interval := range intervals {
			if interval.StartedAt.In(location).Format("2006-01") != label {
				bucket.CrossesPeriod = true
				break
			}
		}
		result = append(result, bucket)
	}
	slices.SortFunc(result, func(a, b MonthBucket) int { return cmp.Compare(a.Label, b.Label) })
	return result
}
