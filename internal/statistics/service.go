package statistics

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/store"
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
	events, err := eventsFromEntries(entries, request.VehicleID, request.Mode)
	if err != nil {
		return Report{}, err
	}
	mode := fuelcalc.Odometer
	if request.Mode == ModeTrip {
		mode = fuelcalc.Trip
	}
	result, err := fuelcalc.Recompute(events, fuelcalc.Config{Mode: mode, RollingWindow: request.RollingWindow})
	if err != nil {
		return Report{}, err
	}
	location := request.Location
	if location == nil {
		location = time.UTC
	}
	return project(result, events, request, location), nil
}

func eventsFromEntries(
	entries []store.StatsInput, vehicleID uuid.UUID, mode CalculationMode,
) ([]fuelcalc.Event, error) {
	parsedVehicle, err := domain.NewVehicleID(domain.RawID(vehicleID.String()))
	if err != nil {
		return nil, err
	}
	events := make([]fuelcalc.Event, 0, len(entries))
	for _, entry := range entries {
		event, eventErr := eventFromEntry(entry, parsedVehicle, mode)
		if eventErr != nil {
			return nil, eventErr
		}
		events = append(events, event)
	}
	return events, nil
}

func eventFromEntry(entry store.StatsInput, vehicle domain.VehicleID, mode CalculationMode) (fuelcalc.Event, error) {
	fillID, err := domain.NewFillID(domain.RawID(entry.ID.String()))
	if err != nil {
		return fuelcalc.Event{}, err
	}
	unitRaw := "l"
	if entry.VolumeUnit != nil && *entry.VolumeUnit != "" {
		unitRaw = *entry.VolumeUnit
	}
	unit, err := domain.NewVolumeUnit(domain.RawUnit(unitRaw))
	if err != nil {
		return fuelcalc.Event{}, err
	}
	volumeRaw := "0"
	if entry.Volume != nil && *entry.Volume != "" {
		volumeRaw = *entry.Volume
	}
	volume, err := domain.NewVolume(domain.RawDecimal(volumeRaw), unit)
	if err != nil {
		return fuelcalc.Event{}, err
	}
	event := fuelcalc.Event{
		ID: fillID, VehicleID: vehicle, OccurredOn: entry.OccurredAt,
		Epoch: entry.EpochID.String(), Status: fillStatus(entry.FillStatus),
		Missed: entry.FillStatus == "missed", Volume: volume,
	}
	if distanceErr := setDistance(&event, entry, mode); distanceErr != nil {
		return fuelcalc.Event{}, distanceErr
	}
	total, err := parseMoney(entry)
	if err != nil {
		return fuelcalc.Event{}, err
	}
	event.Total = total
	return event, nil
}

func setDistance(event *fuelcalc.Event, entry store.StatsInput, mode CalculationMode) error {
	if entry.DistanceInput == nil || entry.DistanceUnit == nil {
		return nil
	}
	distance, err := domain.NewDistance(domain.RawDecimal(*entry.DistanceInput), distanceUnit(*entry.DistanceUnit))
	if err != nil {
		return err
	}
	if mode == ModeTrip {
		event.TripDistance = distance
		return nil
	}
	event.Odometer = distance
	return nil
}

func parseMoney(entry store.StatsInput) (domain.Money, error) {
	if entry.UnitPrice == nil || entry.Currency == nil || *entry.UnitPrice == "" {
		return domain.Money{}, nil
	}
	currency, err := domain.NewCurrency(domain.RawCurrency(*entry.Currency))
	if err != nil {
		return domain.Money{}, err
	}
	return domain.NewMoney(domain.RawDecimal(*entry.UnitPrice), currency)
}

func project(result fuelcalc.Result, events []fuelcalc.Event, request Request, location *time.Location) Report {
	rows := make([]Point, 0, len(result.Intervals))
	gaps := make([]string, 0)
	for _, interval := range result.Intervals {
		point := Point{
			At: interval.EndedAt, Label: interval.EndedAt.In(location).Format("2006-01-02"),
			Distance: display(interval.Distance.String(), request.DistanceUnit, true),
			Fuel:     display(interval.Volume.String(), request.VolumeUnit, false),
			Value:    displayEconomy(interval.Economy.String(), request),
		}
		if !interval.Gap.Valid() {
			point.Gap = string(interval.Gap.Reason)
			gaps = appendUnique(gaps, point.Gap)
		}
		rows = append(rows, point)
	}
	return Report{
		Summary: summary(result, request), Chart: ChartSeries{Points: rows},
		Table: AccessibleTable{Rows: append([]Point(nil), rows...)}, Rolling: rollingPoints(result.Rolling, request),
		Months: months(result.Intervals, request, location), Odometer: odometerPoints(events, request), Gaps: gaps,
	}
}

func summary(result fuelcalc.Result, request Request) Summary {
	last, best := "", ""
	for _, interval := range result.Intervals {
		if interval.Gap.Valid() {
			last = displayEconomy(interval.Economy.String(), request)
			if best == "" || compare(interval.Economy.String(), best, request) > 0 {
				best = last
			}
		}
	}
	spend := map[string]CurrencySummary{}
	for currency, value := range result.Totals.Spend {
		spend[currency] = CurrencySummary{
			Spend:           value.String(),
			AveragePrice:    displayPrice(result.Totals.PricePerVolume[currency].String(), request.VolumeUnit),
			CostPerDistance: displayCost(result.Totals.CostPerDistance[currency].String(), request.DistanceUnit),
		}
	}
	return Summary{
		AverageEconomy: displayEconomy(result.Totals.Economy.String(), request), LastEconomy: last,
		BestEconomy: best, Distance: display(result.Totals.Distance.String(), request.DistanceUnit, true),
		Fuel:        display(result.Totals.Volume.String(), request.VolumeUnit, false),
		FuelUpCount: countValid(result), Spend: spend,
	}
}

func rollingPoints(points []fuelcalc.SeriesPoint, request Request) []Point {
	result := make([]Point, 0, len(points))
	for _, point := range points {
		result = append(result, Point{
			At: point.At, Label: point.At.Format("2006-01-02"), Value: displayEconomy(point.Economy.String(), request),
			Distance: display(point.Distance.String(), request.DistanceUnit, true),
			Fuel:     display(point.Volume.String(), request.VolumeUnit, false), Gap: string(point.Gap.Reason),
		})
	}
	return result
}

func months(intervals []fuelcalc.Interval, request Request, location *time.Location) []MonthBucket {
	byMonth := map[string]MonthBucket{}
	for _, interval := range intervals {
		if interval.Gap.Valid() {
			end, start := interval.EndedAt.In(location), interval.StartedAt.In(location)
			label := end.Format("2006-01")
			bucket := byMonth[label]
			bucket.Label = label
			bucket.Distance = add(bucket.Distance, display(interval.Distance.String(), request.DistanceUnit, true))
			bucket.Fuel = add(bucket.Fuel, display(interval.Volume.String(), request.VolumeUnit, false))
			bucket.Economy = displayEconomy(divide(bucket.Distance, bucket.Fuel), request)
			if bucket.Spend == nil {
				bucket.Spend = map[string]string{}
			}
			currency := interval.Currency.String()
			bucket.Spend[currency] = add(bucket.Spend[currency], interval.Spend.String())
			bucket.CrossesPeriod = !start.IsZero() && start.Format("2006-01") != label
			byMonth[label] = bucket
		}
	}
	result := make([]MonthBucket, 0, len(byMonth))
	for _, bucket := range byMonth {
		result = append(result, bucket)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Label < result[j].Label })
	return result
}

func odometerPoints(events []fuelcalc.Event, request Request) []Point {
	result := make([]Point, 0)
	for _, event := range events {
		if event.Odometer.Unit() != 0 {
			result = append(result, Point{
				At: event.OccurredOn, Label: event.OccurredOn.Format("2006-01-02"),
				Value: display(event.Odometer.String(), request.DistanceUnit, true),
			})
		}
	}
	return result
}

func countValid(result fuelcalc.Result) int {
	count := 0
	for _, interval := range result.Intervals {
		if interval.Gap.Valid() {
			count++
		}
	}
	return count
}

func fillStatus(value string) domain.FillStatus {
	if value == "partial" {
		return domain.NewPartialFill()
	}
	return domain.NewFullFill()
}

func distanceUnit(value string) domain.DistanceUnit {
	if value == "km" {
		return domain.Kilometers
	}
	return domain.Miles
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
