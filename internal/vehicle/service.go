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

// ErrNicknameRequired indicates a blank vehicle nickname.
var ErrNicknameRequired = errors.New("vehicle: nickname is required")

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
	return s.UpdateWithMode(ctx, ownerID, vehicleID, input, false, version)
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
	return s.Patch(ctx, ownerID, vehicleID, version, nil, new(true))
}

// Reactivate restores a retired vehicle to active-entry defaults.
func (s *Service) Reactivate(ctx context.Context, ownerID, vehicleID uuid.UUID, version int64) (Vehicle, error) {
	return s.Patch(ctx, ownerID, vehicleID, version, nil, new(false))
}

// Patch changes the nickname and lifecycle in one version-checked write.
func (s *Service) Patch(
	ctx context.Context, ownerID, vehicleID uuid.UUID, version int64, name *string, retired *bool,
) (Vehicle, error) {
	profile, err := s.repository.GetVehicleProfile(ctx, ownerID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if profile.RowVersion != version {
		return Vehicle{}, store.ErrConflict
	}
	if name != nil {
		profile.Nickname = strings.TrimSpace(*name)
		if profile.Nickname == "" {
			return Vehicle{}, ErrNicknameRequired
		}
	}
	if retired != nil {
		profile.ArchivedAt = nil
		if *retired {
			profile.ArchivedAt = new(s.now())
		}
	}
	updated, err := s.repository.UpdateVehicleProfile(ctx, profile, version, nil)
	if err != nil {
		return Vehicle{}, err
	}
	return fromStore(updated)
}

func parseProfile(ownerID, id uuid.UUID, input Input, now time.Time) (store.VehicleProfile, error) {
	if strings.TrimSpace(input.Nickname) == "" {
		return store.VehicleProfile{}, ErrNicknameRequired
	}
	var modelYear *int
	if input.Year != nil {
		if *input.Year < 1886 || *input.Year > now.Year()+1 {
			return store.VehicleProfile{}, errors.New("vehicle: invalid year")
		}
		value := *input.Year
		modelYear = &value
	}
	input.Timezone = strings.TrimSpace(input.Timezone)
	if input.Timezone == "" || input.Timezone == "Local" {
		return store.VehicleProfile{}, errors.New("vehicle: invalid timezone")
	}
	if _, loadErr := time.LoadLocation(input.Timezone); loadErr != nil {
		return store.VehicleProfile{}, errors.New("vehicle: invalid timezone")
	}
	makeValue := optionalText(input.Make)
	model := optionalText(input.Model)
	profile := store.VehicleProfile{
		ID: id, UserID: ownerID, Nickname: strings.TrimSpace(input.Nickname),
		Make: makeValue, Model: model, ModelYear: modelYear,
		FuelType: input.FuelType, Currency: input.Currency,
		DistanceUnit: input.DistanceUnit, VolumeUnit: input.VolumeUnit,
		EconomyUnit: input.EconomyUnit, Timezone: input.Timezone, Mode: input.Mode,
	}
	if _, err := parseEnums(profile); err != nil {
		return store.VehicleProfile{}, err
	}
	return profile, nil
}

func parseEnums(profile store.VehicleProfile) (Vehicle, error) {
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
	return Vehicle{
		FuelType: fuelType, Currency: currency, DistanceUnit: distance,
		VolumeUnit: volume, EconomyUnit: economy, Mode: mode,
	}, nil
}

func fromStore(profile store.VehicleProfile) (Vehicle, error) {
	vehicle, err := parseEnums(profile)
	if err != nil {
		return Vehicle{}, err
	}
	vehicle.ID, vehicle.OwnerID = profile.ID, profile.UserID
	vehicle.CreatedAt, vehicle.UpdatedAt = profile.CreatedAt, profile.UpdatedAt
	vehicle.Nickname, vehicle.Make, vehicle.Model = profile.Nickname, profile.Make, profile.Model
	vehicle.Timezone, vehicle.Retired, vehicle.Version = profile.Timezone, profile.ArchivedAt != nil, profile.RowVersion
	if profile.ModelYear != nil {
		year := *profile.ModelYear
		vehicle.Year = &year
	}
	return vehicle, nil
}

func optionalText(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}
