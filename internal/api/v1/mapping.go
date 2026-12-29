package v1

import (
	"context"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// Reports and storage allow six fractional digits. The API allows four.
func apiDecimal(value string) string {
	if value == "" {
		return "0"
	}
	if _, fraction, _ := strings.Cut(value, "."); len(fraction) > 4 {
		if number, ok := new(big.Rat).SetString(value); ok {
			return number.FloatString(4)
		}
	}
	return value
}

func apiVolumeUnit(unit string) gen.FuelUnit {
	if unit == string(vehicle.VolumeUnitUSGallons) || unit == string(gen.GallonUs) {
		return gen.GallonUs
	}
	return gen.Liter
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
		Id: item.ID.String(), Name: item.Nickname, FuelUnit: apiVolumeUnit(string(item.VolumeUnit)),
		Currency: gen.Currency(item.Currency), Status: status, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func mapEntry(item fuelentry.Entry) gen.FuelEntry {
	unit := apiVolumeUnit(ptrString(item.VolumeUnit))
	currency := gen.USD
	if item.Currency != nil {
		currency = gen.Currency(*item.Currency)
	}
	status := gen.FuelEntryStatusPosted
	if item.FillStatus == "voided" {
		status = gen.FuelEntryStatusVoided
	}
	tags := make(gen.TagList, 0, len(item.Tags))
	tags = append(tags, item.Tags...)
	return gen.FuelEntry{
		Id: item.ID.String(), VehicleId: item.VehicleID.String(), OccurredOn: gen.LocalDate{Time: item.OccurredAt},
		Quantity: apiDecimal(ptrString(item.Volume)), Unit: unit, Total: apiDecimal(ptrString(item.UnitPrice)),
		Currency: currency, Status: status, Tags: tags,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func (s Server) activeVehicle(ctx context.Context, owner uuid.UUID) (vehicle.Vehicle, error) {
	if s.vehicles == nil {
		return vehicle.Vehicle{}, ErrResourceHandlerUnavailable
	}
	items, err := s.vehicles.ListActive(ctx, owner)
	if err != nil {
		return vehicle.Vehicle{}, err
	}
	if len(items) != 1 {
		return vehicle.Vehicle{}, &problemStatusError{
			kind: "active-vehicle", title: "Exactly one active vehicle is required", status: http.StatusBadRequest,
		}
	}
	return items[0], nil
}

func (s Server) report(ctx context.Context, from, until *gen.LocalDate) (statistics.Report, vehicle.Vehicle, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.statistics == nil {
		return statistics.Report{}, vehicle.Vehicle{}, unavailable(err)
	}
	item, err := s.activeVehicle(ctx, owner)
	if err != nil {
		return statistics.Report{}, vehicle.Vehicle{}, err
	}
	start, end := dateRange(from, until, s.now())
	mode := statistics.ModeOdometer
	if item.Mode == vehicle.TrackingModeTrip {
		mode = statistics.ModeTrip
	}
	report, err := s.statistics.Report(ctx, statistics.Request{
		OwnerID: owner, VehicleID: item.ID, From: start, Until: end,
		Mode: mode, Location: time.UTC, DecimalPlaces: 4, DistanceUnit: string(item.DistanceUnit),
		VolumeUnit: storeVolumeUnit(apiVolumeUnit(string(item.VolumeUnit))), EconomyUnit: string(item.EconomyUnit),
	})
	return report, item, err
}
