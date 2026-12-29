package v1

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// Decimal parses a decimal using the OpenAPI scale and lexical constraints.
func Decimal(raw string) (domain.Decimal, error) {
	if !decimalPattern.MatchString(raw) {
		return domain.Decimal{}, domain.ErrDecimalPrecision
	}
	return domain.NewDecimal(domain.RawDecimal(raw))
}

var decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,12})(\.[0-9]{1,4})?$`)

// VolumeUnit maps OpenAPI volume tokens to domain units.
func VolumeUnit(raw string) (domain.VolumeUnit, error) {
	if raw == "liter" {
		raw = "l"
	}
	if raw == "gallon_us" {
		raw = "gal_us"
	}
	return domain.NewVolumeUnit(domain.RawUnit(raw))
}

// LocalDate parses an ISO calendar date without a timezone.
func LocalDate(raw string) (time.Time, error) {
	return time.Parse("2006-01-02", raw)
}

// OccurrenceTime parses an RFC 3339 timestamp with an explicit offset.
func OccurrenceTime(raw string) (time.Time, error) {
	value, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse occurrence time: %w", err)
	}
	parsed, err := domain.NewOccurrenceTime(value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.Time(), nil
}

// ETag formats a strong row-version validator.
func ETag(rowVersion int64) string { return fmt.Sprintf(`"%d"`, rowVersion) }

// CheckETag verifies a strong If-Match row-version validator.
func CheckETag(value string, rowVersion int64) error {
	return security.CheckIfMatch(value, rowVersion)
}

func storeVolumeUnit(unit gen.FuelUnit) string {
	if unit == gen.GallonUs {
		return string(vehicle.VolumeUnitUSGallons)
	}
	return string(vehicle.VolumeUnitL)
}

func mapVehicle(item vehicle.Vehicle) gen.Vehicle {
	status := gen.Active
	if item.Retired {
		status = gen.Archived
	}
	return gen.Vehicle{
		Id: item.ID.String(), Name: item.Nickname, FuelUnit: gen.FuelUnit(item.VolumeUnit),
		Currency: gen.Currency(item.Currency), Status: status, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func mapEntry(item fuelentry.Entry) gen.FuelEntry {
	unit := gen.Liter
	if item.VolumeUnit != nil && (*item.VolumeUnit == "gal_us" || *item.VolumeUnit == string(gen.GallonUs)) {
		unit = gen.GallonUs
	}
	currency := gen.USD
	if item.Currency != nil {
		currency = gen.Currency(*item.Currency)
	}
	quantity, total := "0", "0"
	if item.Volume != nil {
		quantity = *item.Volume
	}
	if item.UnitPrice != nil {
		total = *item.UnitPrice
	}
	status := gen.Posted
	if item.FillStatus == "voided" {
		status = gen.Voided
	}
	tags := make(gen.TagList, 0, len(item.Tags))
	tags = append(tags, item.Tags...)
	return gen.FuelEntry{
		Id: item.ID.String(), VehicleId: item.VehicleID.String(), OccurredOn: gen.LocalDate{Time: item.OccurredAt},
		Quantity: quantity, Unit: unit, Total: total, Currency: currency, Status: status, Tags: tags,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func (s Server) report(ctx context.Context, from, until *gen.LocalDate) (statistics.Report, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.statistics == nil || s.vehicles == nil {
		return statistics.Report{}, unavailable(err)
	}
	items, err := s.vehicles.ListActive(ctx, owner)
	if err != nil {
		return statistics.Report{}, err
	}
	if len(items) != 1 {
		return statistics.Report{}, ErrResourceHandlerUnavailable
	}
	start, end := dateRange(from, until, s.now())
	mode := statistics.ModeOdometer
	if items[0].Mode == vehicle.TrackingModeTrip {
		mode = statistics.ModeTrip
	}
	return s.statistics.Report(ctx, statistics.Request{
		OwnerID: owner, VehicleID: items[0].ID, From: start, Until: end,
		Mode: mode, Location: time.UTC, DecimalPlaces: 4,
	})
}
