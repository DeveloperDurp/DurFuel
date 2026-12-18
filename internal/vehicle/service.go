// Package vehicle provides owner-scoped vehicle profile services.
package vehicle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

// Repository persists owner-scoped vehicle profiles and calculation epochs.
type Repository interface {
	CreateVehicleProfile(context.Context, store.VehicleProfile, store.CalculationEpoch) (store.VehicleProfile, error)
	GetVehicleProfile(context.Context, uuid.UUID, uuid.UUID) (store.VehicleProfile, error)
	ListVehicleProfiles(context.Context, uuid.UUID, bool) ([]store.VehicleProfile, error)
	UpdateVehicleProfile(
		context.Context, store.VehicleProfile, int64, *store.CalculationEpoch,
	) (store.VehicleProfile, error)
}

// Service manages vehicle profiles, preferences, lifecycle, and epochs.
type Service struct {
	repository Repository
	now        func() time.Time
}

// NewService constructs a vehicle service with an injected clock.
func NewService(repository Repository, now func() time.Time) *Service {
	return &Service{repository: repository, now: now}
}

// Create creates an owner-scoped vehicle and its initial epoch.
func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, input Input) (Vehicle, error) {
	profile, err := parseProfile(ownerID, uuid.New(), input, s.now())
	if err != nil {
		return Vehicle{}, err
	}
	epoch := store.CalculationEpoch{
		ID: uuid.New(), VehicleID: profile.ID, UserID: ownerID,
		Mode: profile.Mode, StartedAt: s.now(),
	}
	created, err := s.repository.CreateVehicleProfile(ctx, profile, epoch)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(created)
}

// Get returns a vehicle only when it belongs to ownerID.
func (s *Service) Get(ctx context.Context, ownerID, vehicleID uuid.UUID) (Vehicle, error) {
	profile, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(profile)
}

// ListActive returns vehicles available as active-entry defaults.
func (s *Service) ListActive(ctx context.Context, ownerID uuid.UUID) ([]Vehicle, error) {
	return s.list(ctx, ownerID, true)
}

// List returns all owner-scoped vehicles, including retired history.
func (s *Service) List(ctx context.Context, ownerID uuid.UUID) ([]Vehicle, error) {
	return s.list(ctx, ownerID, false)
}

func (s *Service) list(ctx context.Context, ownerID uuid.UUID, activeOnly bool) ([]Vehicle, error) {
	profiles, err := s.repository.ListVehicleProfiles(ctx, ownerID, activeOnly)
	if err != nil {
		return nil, err
	}
	vehicles := make([]Vehicle, 0, len(profiles))
	for _, profile := range profiles {
		vehicle, convertErr := fromStore(profile)
		if convertErr != nil {
			return nil, convertErr
		}
		vehicles = append(vehicles, vehicle)
	}
	return vehicles, nil
}

// Update changes profile and display preferences with optimistic concurrency.
func (s *Service) Update(
	ctx context.Context, ownerID, vehicleID uuid.UUID, input Input, version int64,
) (Vehicle, error) {
	current, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if input.Mode != current.Mode {
		return Vehicle{}, fmt.Errorf("vehicle mode update: %w", ErrConfirmationRequired)
	}
	profile, err := parseProfile(ownerID, vehicleID, input, s.now())
	if err != nil {
		return Vehicle{}, err
	}
	profile.ArchivedAt = current.ArchivedAt
	updated, err := s.repository.UpdateVehicleProfile(ctx, profile, version, nil)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(updated)
}

// ValidateInput validates vehicle profile fields without persisting changes.
func ValidateInput(input Input, now time.Time) error {
	_, err := parseProfile(uuid.Nil, uuid.Nil, input, now)
	return err
}

// UpdateWithMode validates the full profile and commits profile and optional tracking mode epoch atomically.
func (s *Service) UpdateWithMode(
	ctx context.Context, ownerID, vehicleID uuid.UUID, input Input, confirmMode bool, version int64,
) (Vehicle, error) {
	profile, err := parseProfile(ownerID, vehicleID, input, s.now())
	if err != nil {
		return Vehicle{}, err
	}
	current, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if current.RowVersion != version {
		return Vehicle{}, store.ErrConflict
	}
	var epoch *store.CalculationEpoch
	if profile.Mode != current.Mode {
		if !confirmMode {
			return Vehicle{}, fmt.Errorf("vehicle mode update: %w", ErrConfirmationRequired)
		}
		epoch = &store.CalculationEpoch{
			ID: uuid.New(), VehicleID: vehicleID, UserID: ownerID,
			Mode: profile.Mode, StartedAt: s.now(),
		}
	}
	profile.ArchivedAt = current.ArchivedAt
	profile.RowVersion = current.RowVersion
	updated, err := s.repository.UpdateVehicleProfile(ctx, profile, version, epoch)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(updated)
}

// ChangeMode changes tracking mode only after explicit confirmation.
func (s *Service) ChangeMode(
	ctx context.Context, ownerID, vehicleID uuid.UUID, rawMode string,
	confirmed bool, version int64,
) (Vehicle, error) {
	if !confirmed {
		return Vehicle{}, ErrConfirmationRequired
	}
	current, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if current.RowVersion != version {
		return Vehicle{}, store.ErrConflict
	}
	mode, err := ParseTrackingMode(rawMode)
	if err != nil {
		return Vehicle{}, err
	}
	if mode == TrackingMode(current.Mode) {
		return fromStore(current)
	}
	profile := current
	profile.Mode = string(mode)
	startedAt := s.now()
	epoch := &store.CalculationEpoch{
		ID: uuid.New(), VehicleID: vehicleID, UserID: ownerID,
		Mode: string(mode), StartedAt: startedAt,
	}
	updated, err := s.repository.UpdateVehicleProfile(ctx, profile, version, epoch)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(updated)
}

// Retire removes a vehicle from active-entry defaults without deleting history.
func (s *Service) Retire(ctx context.Context, ownerID, vehicleID uuid.UUID, version int64) (Vehicle, error) {
	return s.setRetired(ctx, ownerID, vehicleID, version, true)
}

// Reactivate restores a retired vehicle to active-entry defaults.
func (s *Service) Reactivate(ctx context.Context, ownerID, vehicleID uuid.UUID, version int64) (Vehicle, error) {
	return s.setRetired(ctx, ownerID, vehicleID, version, false)
}

func (s *Service) setRetired(
	ctx context.Context, ownerID, vehicleID uuid.UUID, version int64, retired bool,
) (Vehicle, error) {
	profile, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if retired {
		now := s.now()
		profile.ArchivedAt = &now
	} else {
		profile.ArchivedAt = nil
	}
	updated, err := s.repository.UpdateVehicleProfile(ctx, profile, version, nil)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(updated)
}

func parseProfile(ownerID, id uuid.UUID, input Input, now time.Time) (store.VehicleProfile, error) {
	if strings.TrimSpace(input.Nickname) == "" {
		return store.VehicleProfile{}, errors.New("vehicle: nickname is required")
	}
	fuelType, err := ParseFuelType(input.FuelType)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	currency, err := ParseCurrency(input.Currency)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	distance, err := ParseDistanceUnit(input.DistanceUnit)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	volume, err := ParseVolumeUnit(input.VolumeUnit)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	economy, err := ParseEconomyUnit(input.EconomyUnit)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	mode, err := ParseTrackingMode(input.Mode)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	var modelYear *int
	if input.Year != nil {
		if *input.Year < 1886 || *input.Year > now.Year()+1 {
			return store.VehicleProfile{}, errors.New("vehicle: invalid year")
		}
		value := *input.Year
		modelYear = &value
	}
	if _, loadErr := time.LoadLocation(input.Timezone); loadErr != nil {
		return store.VehicleProfile{}, errors.New("vehicle: invalid timezone")
	}
	makeValue := optionalText(input.Make)
	model := optionalText(input.Model)
	return store.VehicleProfile{
		ID: id, UserID: ownerID, Nickname: strings.TrimSpace(input.Nickname),
		Make: makeValue, Model: model, ModelYear: modelYear,
		FuelType: string(fuelType), Currency: string(currency),
		DistanceUnit: string(distance), VolumeUnit: string(volume),
		EconomyUnit: string(economy), Timezone: input.Timezone, Mode: string(mode),
	}, nil
}

func fromStore(profile store.VehicleProfile) (Vehicle, error) {
	fuelType, err := ParseFuelType(profile.FuelType)
	if err != nil {
		return Vehicle{}, err
	}
	currency, err := ParseCurrency(profile.Currency)
	if err != nil {
		return Vehicle{}, err
	}
	distance, err := ParseDistanceUnit(profile.DistanceUnit)
	if err != nil {
		return Vehicle{}, err
	}
	volume, err := ParseVolumeUnit(profile.VolumeUnit)
	if err != nil {
		return Vehicle{}, err
	}
	economy, err := ParseEconomyUnit(profile.EconomyUnit)
	if err != nil {
		return Vehicle{}, err
	}
	mode, err := ParseTrackingMode(profile.Mode)
	if err != nil {
		return Vehicle{}, err
	}
	var year *int
	if profile.ModelYear != nil {
		value := *profile.ModelYear
		year = &value
	}
	return Vehicle{
		CreatedAt: profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
		ID: profile.ID, OwnerID: profile.UserID, Nickname: profile.Nickname,
		Make: profile.Make, Model: profile.Model, Year: year,
		FuelType: fuelType, Currency: currency,
		DistanceUnit: distance, VolumeUnit: volume, EconomyUnit: economy,
		Timezone: profile.Timezone, Mode: mode,
		Retired: profile.ArchivedAt != nil, Version: profile.RowVersion,
	}, nil
}

func optionalText(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}
