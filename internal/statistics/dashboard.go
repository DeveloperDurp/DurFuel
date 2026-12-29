package statistics

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

const defaultRecentActivityLimit = 5

// ErrDashboardRepositoryUnavailable indicates the backing repository cannot serve batched dashboard queries.
var ErrDashboardRepositoryUnavailable = errors.New("statistics: dashboard repository unavailable")

// DashboardRepository provides batched owner-scoped history retrieval for active vehicles.
type DashboardRepository interface {
	ListActiveVehicleEntries(context.Context, uuid.UUID) ([]store.DashboardEntry, error)
}

// VehicleSummary holds at-a-glance operational metrics for one active vehicle.
type VehicleSummary struct { //nolint:govet // fields are grouped by presentation concern.
	LatestFillAt       *time.Time
	AverageEconomyRat  *big.Rat
	LastEconomyRat     *big.Rat
	LatestOdometer     string
	LatestOdometerUnit string
	LatestTrip         string
	LatestTripUnit     string
	AverageEconomy     string
	LastEconomy        string
	ChainStatus        string
	ChainStatusLabel   string
	EntryCount         int
}

// RecentActivityItem represents one recent fill-up across active vehicles.
type RecentActivityItem struct { //nolint:govet // fields mirror entry projection order.
	OccurredAt      time.Time
	VehicleNickname string
	FillStatus      string
	VehicleMode     string
	Distance        *string
	DistanceUnit    *string
	Volume          *string
	VolumeUnit      *string
	UnitPrice       *string
	Currency        *string
	EntryID         uuid.UUID
	VehicleID       uuid.UUID
}

// DashboardSummary aggregates per-vehicle operational metrics and recent fill-ups.
type DashboardSummary struct {
	LatestActivityAt *time.Time
	Vehicles         map[uuid.UUID]VehicleSummary
	RecentActivity   []RecentActivityItem
	TotalEntries     int
}

// DashboardSummary computes per-vehicle metrics and recent activity for active vehicles in one batched query.
func (s *Service) DashboardSummary(
	ctx context.Context, ownerID uuid.UUID, vehicles []vehicle.Vehicle,
) (DashboardSummary, error) {
	result := DashboardSummary{
		Vehicles: make(map[uuid.UUID]VehicleSummary, len(vehicles)),
	}
	if len(vehicles) == 0 {
		return result, nil
	}
	batchRepo, ok := s.repository.(DashboardRepository)
	if !ok {
		return DashboardSummary{}, ErrDashboardRepositoryUnavailable
	}
	allEntries, err := batchRepo.ListActiveVehicleEntries(ctx, ownerID)
	if err != nil {
		return DashboardSummary{}, err
	}

	activeByID := make(map[uuid.UUID]vehicle.Vehicle, len(vehicles))
	for _, item := range vehicles {
		activeByID[item.ID] = item
	}

	entriesByVehicle := make(map[uuid.UUID][]store.DashboardEntry, len(vehicles))
	recent := make([]RecentActivityItem, 0, defaultRecentActivityLimit+1)
	for _, entry := range allEntries {
		activeVehicle, active := activeByID[entry.VehicleID]
		if !active {
			continue
		}
		entriesByVehicle[entry.VehicleID] = append(entriesByVehicle[entry.VehicleID], entry)
		recent = insertRecentActivity(recent, RecentActivityItem{
			EntryID:         entry.ID,
			VehicleID:       entry.VehicleID,
			VehicleNickname: activeVehicle.Nickname,
			OccurredAt:      entry.OccurredAt,
			FillStatus:      entry.FillStatus,
			VehicleMode:     entry.VehicleMode,
			Distance:        entry.DistanceInput,
			DistanceUnit:    entry.DistanceUnit,
			Volume:          entry.Volume,
			VolumeUnit:      entry.VolumeUnit,
			UnitPrice:       entry.UnitPrice,
			Currency:        entry.Currency,
		}, defaultRecentActivityLimit)
	}

	for _, item := range vehicles {
		vehicleEntries := entriesByVehicle[item.ID]
		vehicleSummary, sumErr := summarizeVehicle(item, vehicleEntries)
		if sumErr != nil {
			return DashboardSummary{}, sumErr
		}
		result.Vehicles[item.ID] = vehicleSummary
		result.TotalEntries += vehicleSummary.EntryCount
	}

	if len(recent) > 0 {
		latest := recent[0].OccurredAt
		result.LatestActivityAt = &latest
	}
	result.RecentActivity = recent
	return result, nil
}

func insertRecentActivity(
	recent []RecentActivityItem, candidate RecentActivityItem, limit int,
) []RecentActivityItem {
	index := sort.Search(len(recent), func(i int) bool {
		return recentActivityAfter(candidate, recent[i])
	})
	if index >= limit {
		return recent
	}
	if len(recent) < limit {
		recent = append(recent, RecentActivityItem{})
	}
	copy(recent[index+1:], recent[index:])
	recent[index] = candidate
	return recent
}

func recentActivityAfter(left, right RecentActivityItem) bool {
	if left.OccurredAt.Equal(right.OccurredAt) {
		return left.EntryID.String() > right.EntryID.String()
	}
	return left.OccurredAt.After(right.OccurredAt)
}

func summarizeVehicle(item vehicle.Vehicle, entries []store.DashboardEntry) (VehicleSummary, error) {
	summary := VehicleSummary{
		EntryCount:       len(entries),
		ChainStatus:      "empty",
		ChainStatusLabel: "No fill-ups yet",
	}
	if len(entries) == 0 {
		return summary, nil
	}

	ordered := append([]store.DashboardEntry(nil), entries...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].OccurredAt.Equal(ordered[j].OccurredAt) {
			return ordered[i].ID.String() < ordered[j].ID.String()
		}
		return ordered[i].OccurredAt.Before(ordered[j].OccurredAt)
	})

	latest := ordered[len(ordered)-1]
	latestAt := latest.OccurredAt
	summary.LatestFillAt = &latestAt

	populateLatestDistance(&summary, item, ordered)

	intervals, err := recomputeVehicleEpochs(item, ordered)
	if err != nil {
		return VehicleSummary{}, err
	}

	units := unitsFor(Request{
		DistanceUnit: string(cmp.Or(item.DistanceUnit, vehicle.DistanceUnitMI)),
		VolumeUnit:   string(cmp.Or(item.VolumeUnit, vehicle.VolumeUnitUSGallons)),
		EconomyUnit:  string(cmp.Or(item.EconomyUnit, vehicle.EconomyDistancePerVolume)),
	})

	totalDistance := new(big.Rat)
	totalVolume := new(big.Rat)
	var lastValidInterval fuelcalc.Interval
	for _, interval := range intervals {
		if interval.Gap.Valid() {
			totalDistance.Add(totalDistance, interval.Distance.Rat())
			totalVolume.Add(totalVolume, interval.Volume.Rat())
			lastValidInterval = interval
		}
	}
	if totalVolume.Sign() > 0 {
		overallCanonical := new(big.Rat).Quo(totalDistance, totalVolume)
		avgRat := units.economy(overallCanonical)
		lastRat := units.economy(lastValidInterval.Economy.Rat())
		summary.AverageEconomyRat = avgRat
		summary.LastEconomyRat = lastRat
		summary.AverageEconomy = units.format(avgRat)
		summary.LastEconomy = units.format(lastRat)
		summary.ChainStatus = "ok"
		summary.ChainStatusLabel = "Active economy"
		return summary, nil
	}

	summary.ChainStatus, summary.ChainStatusLabel = classifyIncompleteChain(intervals[len(intervals)-1].Gap.Reason)
	return summary, nil
}

type epochGroup struct {
	entries []store.DashboardEntry
	id      uuid.UUID
}

func recomputeVehicleEpochs(
	item vehicle.Vehicle, ordered []store.DashboardEntry,
) ([]fuelcalc.Interval, error) {
	groups := make([]epochGroup, 0, 1)
	for _, entry := range ordered {
		if len(groups) == 0 || groups[len(groups)-1].id != entry.EpochID {
			groups = append(groups, epochGroup{id: entry.EpochID})
		}
		last := len(groups) - 1
		groups[last].entries = append(groups[last].entries, entry)
	}

	calcMode := fuelcalc.Odometer
	if item.Mode == vehicle.TrackingModeTrip {
		calcMode = fuelcalc.Trip
	}
	allIntervals := make([]fuelcalc.Interval, 0, len(ordered))
	for _, group := range groups {
		statsInputs := make([]store.StatsInput, 0, len(group.entries))
		for _, entry := range group.entries {
			statsInputs = append(statsInputs, entry.StatsInput)
		}
		events, err := fuelentry.EventsFromEntries(statsInputs)
		if err != nil {
			return nil, err
		}
		recomputed, err := fuelcalc.Recompute(events, fuelcalc.Config{Mode: calcMode})
		if err != nil {
			return nil, err
		}
		allIntervals = append(allIntervals, recomputed.Intervals...)
	}

	return allIntervals, nil
}

func populateLatestDistance(
	summary *VehicleSummary, item vehicle.Vehicle, ordered []store.DashboardEntry,
) {
	targetUnit := string(cmp.Or(item.DistanceUnit, vehicle.DistanceUnitMI))
	for index := len(ordered) - 1; index >= 0; index-- {
		entry := ordered[index]
		if entry.DistanceInput == nil || strings.TrimSpace(*entry.DistanceInput) == "" {
			continue
		}
		if item.Mode == vehicle.TrackingModeTrip {
			if entry.VehicleMode != "" && entry.VehicleMode != string(vehicle.TrackingModeTrip) {
				continue
			}
			unit := distanceUnitOrDefault(entry.DistanceUnit, targetUnit)
			summary.LatestTrip = convertDistanceForDisplay(*entry.DistanceInput, unit, targetUnit)
			summary.LatestTripUnit = targetUnit
			return
		}
		if entry.VehicleMode != "" && entry.VehicleMode != string(vehicle.TrackingModeOdometer) {
			continue
		}
		unit := distanceUnitOrDefault(entry.DistanceUnit, targetUnit)
		summary.LatestOdometer = convertDistanceForDisplay(*entry.DistanceInput, unit, targetUnit)
		summary.LatestOdometerUnit = targetUnit
		return
	}
}

func convertDistanceForDisplay(rawValue, fromUnit, toUnit string) string {
	trimmed := strings.TrimSpace(rawValue)
	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok {
		return trimmed
	}
	if fromUnit == "mi" && toUnit == "km" {
		rat.Mul(rat, kmPerMile)
	} else if fromUnit == "km" && toUnit == "mi" {
		rat.Quo(rat, kmPerMile)
	}
	return displayUnits{}.format(rat)
}

func classifyIncompleteChain(gapReason fuelcalc.GapReason) (string, string) {
	switch gapReason {
	case fuelcalc.GapFirstBaseline:
		return "baseline", "Baseline only"
	case fuelcalc.GapPartialTail:
		return "incomplete", "Awaiting full fill"
	case fuelcalc.GapMissedMarker:
		return "incomplete", "Reset after missed fill"
	case fuelcalc.GapEpochBoundary, fuelcalc.GapOdometerRollback,
		fuelcalc.GapZeroDistance,
		fuelcalc.GapZeroVolume,
		fuelcalc.GapMissingDistance,
		fuelcalc.GapVehicleBoundary:
	}
	return "incomplete", "Incomplete chain"
}

func distanceUnitOrDefault(unit *string, fallback string) string {
	if unit == nil || strings.TrimSpace(*unit) == "" {
		return fallback
	}
	return strings.TrimSpace(*unit)
}
