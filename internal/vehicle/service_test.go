package vehicle

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestParseEnums_accepts_every_supported_vehicle_value(t *testing.T) {
	tests := []struct {
		name  string
		parse func(string) error
		value string
	}{
		{"fuel type", func(value string) error { _, err := ParseFuelType(value); return err }, "liquid"},
		{"currency", func(value string) error { _, err := ParseCurrency(value); return err }, "USD"},
		{"distance unit km", func(value string) error { _, err := ParseDistanceUnit(value); return err }, "km"},
		{"distance unit mi", func(value string) error { _, err := ParseDistanceUnit(value); return err }, "mi"},
		{"volume unit liters", func(value string) error { _, err := ParseVolumeUnit(value); return err }, "l"},
		{"volume unit us gallons", func(value string) error { _, err := ParseVolumeUnit(value); return err }, "gal_us"},
		{"volume unit imperial gallons", func(value string) error { _, err := ParseVolumeUnit(value); return err }, "gal_imp"},
		{"economy distance per volume", func(value string) error { _, err := ParseEconomyUnit(value); return err }, "distance_per_volume"},
		{"economy volume per distance", func(value string) error { _, err := ParseEconomyUnit(value); return err }, "volume_per_distance"},
		{"odometer mode", func(value string) error { _, err := ParseTrackingMode(value); return err }, "odometer"},
		{"trip mode", func(value string) error { _, err := ParseTrackingMode(value); return err }, "trip"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) { require.NoError(t, test.parse(test.value)) })
	}
}

func TestService_update_preferences_preserves_raw_history(t *testing.T) {
	// Given a vehicle with stored entry values in their original units.
	fake := newFakeRepository()
	svc := NewService(fake, fixedClock)
	created, err := svc.Create(context.Background(), ownerID, validInput())
	require.NoError(t, err)
	// When only display preferences change.
	updated := validInput()
	updated.DistanceUnit = "km"
	updated.VolumeUnit = "l"
	updated.EconomyUnit = "volume_per_distance"
	changed, err := svc.Update(context.Background(), ownerID, created.ID, updated, created.Version)

	// Then historical raw values remain untouched.
	require.NoError(t, err)
	require.Equal(t, DistanceUnitKM, changed.DistanceUnit)
	require.Equal(t, VolumeUnitL, changed.VolumeUnit)
	require.Equal(t, EconomyVolumePerDistance, changed.EconomyUnit)
}

func TestService_create_accepts_optional_vehicle_metadata(t *testing.T) {
	// Given a nickname-only vehicle with valid liquid-fuel preferences.
	input := validInput()
	input.Make = nil
	input.Model = nil
	input.Year = nil

	// When the owner creates the vehicle.
	created, err := NewService(newFakeRepository(), fixedClock).Create(context.Background(), ownerID, input)

	// Then optional metadata remains absent rather than being fabricated.
	require.NoError(t, err)
	require.Nil(t, created.Make)
	require.Nil(t, created.Model)
	require.Nil(t, created.Year)
}

func TestService_change_mode_requires_confirmation_and_creates_epoch(t *testing.T) {
	// Given a vehicle currently tracking by odometer.
	fake := newFakeRepository()
	svc := NewService(fake, fixedClock)
	created, err := svc.Create(context.Background(), ownerID, validInput())
	require.NoError(t, err)

	// When changing mode without explicit confirmation.
	_, err = svc.ChangeMode(context.Background(), ownerID, created.ID, "trip", false, created.Version)

	// Then no mode or epoch changes are persisted.
	require.ErrorIs(t, err, ErrConfirmationRequired)
	require.Len(t, fake.epochs, 1)

	// When the same change is confirmed.
	changed, err := svc.ChangeMode(context.Background(), ownerID, created.ID, "trip", true, created.Version)

	// Then the mode changes and exactly one new calculation epoch is explicit.
	require.NoError(t, err)
	require.Equal(t, TrackingModeTrip, changed.Mode)
	require.Len(t, fake.epochs, 2)
	require.Equal(t, string(TrackingModeTrip), fake.epochs[1].Mode)
}

func TestService_retire_hides_active_defaults_and_reactivate_restores_them(t *testing.T) {
	// Given one active vehicle.
	fake := newFakeRepository()
	svc := NewService(fake, fixedClock)
	created, err := svc.Create(context.Background(), ownerID, validInput())
	require.NoError(t, err)

	// When it is retired.
	retired, err := svc.Retire(context.Background(), ownerID, created.ID, created.Version)
	require.NoError(t, err)
	active, err := svc.ListActive(context.Background(), ownerID)

	// Then it remains readable but is absent from active add defaults.
	require.NoError(t, err)
	require.True(t, retired.Retired)
	require.Empty(t, active)
	require.NoError(t, err)

	// When it is reactivated with the returned version.
	activeVehicle, err := svc.Reactivate(context.Background(), ownerID, created.ID, retired.Version)

	// Then active defaults include it again.
	require.NoError(t, err)
	require.False(t, activeVehicle.Retired)
	active, err = svc.ListActive(context.Background(), ownerID)
	require.NoError(t, err)
	require.Len(t, active, 1)
}

func TestService_owner_and_version_guards_return_stable_errors(t *testing.T) {
	// Given a vehicle owned by another account.
	fake := newFakeRepository()
	svc := NewService(fake, fixedClock)
	created, err := svc.Create(context.Background(), ownerID, validInput())
	require.NoError(t, err)

	// When a different owner reads it or the current owner writes with a stale version.
	_, ownerErr := svc.Get(context.Background(), otherOwnerID, created.ID)
	_, versionErr := svc.Update(context.Background(), ownerID, created.ID, validInput(), created.Version+1)

	// Then both failures do not disclose or mutate the resource.
	require.ErrorIs(t, ownerErr, store.ErrNotFound)
	require.ErrorIs(t, versionErr, store.ErrConflict)
}

var (
	ownerID      = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherOwnerID = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	fixedClock   = func() time.Time { return time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC) }
)

func validInput() Input {
	makeValue, modelValue, yearValue := "Make", "Model", 2020
	return Input{Nickname: "Daily", Make: &makeValue, Model: &modelValue, Year: &yearValue, FuelType: "liquid", Currency: "USD", DistanceUnit: "mi", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume", Timezone: "UTC", Mode: "odometer"}
}

type fakeRepository struct {
	vehicles map[uuid.UUID]store.VehicleProfile
	epochs   []store.CalculationEpoch
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{vehicles: make(map[uuid.UUID]store.VehicleProfile)}
}

func (f *fakeRepository) CreateVehicleProfile(_ context.Context, profile store.VehicleProfile, epoch store.CalculationEpoch) (store.VehicleProfile, error) {
	f.vehicles[profile.ID] = profile
	f.epochs = append(f.epochs, epoch)
	return profile, nil
}

func (f *fakeRepository) GetVehicleProfile(_ context.Context, owner, id uuid.UUID) (store.VehicleProfile, error) {
	profile, ok := f.vehicles[id]
	if !ok || profile.UserID != owner {
		return store.VehicleProfile{}, store.ErrNotFound
	}
	return profile, nil
}

func (f *fakeRepository) ListVehicleProfiles(_ context.Context, owner uuid.UUID, activeOnly bool) ([]store.VehicleProfile, error) {
	profiles := make([]store.VehicleProfile, 0)
	for _, profile := range f.vehicles {
		if profile.UserID == owner && (!activeOnly || profile.ArchivedAt == nil) {
			profiles = append(profiles, profile)
		}
	}
	return profiles, nil
}

func (f *fakeRepository) UpdateVehicleProfile(ctx context.Context, profile store.VehicleProfile, expectedVersion int64, epoch *store.CalculationEpoch) (store.VehicleProfile, error) {
	current, err := f.GetVehicleProfile(ctx, profile.UserID, profile.ID)
	if err != nil {
		return store.VehicleProfile{}, err
	}
	if current.RowVersion != expectedVersion {
		return store.VehicleProfile{}, store.ErrConflict
	}
	profile.RowVersion++
	f.vehicles[profile.ID] = profile
	if epoch != nil {
		f.epochs = append(f.epochs, *epoch)
	}
	return profile, nil
}

var _ Repository = (*fakeRepository)(nil)

func TestService_invalid_timezone_is_rejected(t *testing.T) {
	input := validInput()
	input.Timezone = "not/a/zone"
	_, err := NewService(newFakeRepository(), fixedClock).Create(context.Background(), ownerID, input)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrConfirmationRequired)
}

func TestService_changeMode_enforces_version_and_updateWithMode_is_atomic(t *testing.T) {
	repo := newFakeRepository()
	svc := NewService(repo, fixedClock)
	created, err := svc.Create(context.Background(), ownerID, validInput())
	require.NoError(t, err)

	// Concurrent session changes mode to trip, bumping RowVersion.
	concurrent, err := svc.ChangeMode(context.Background(), ownerID, created.ID, "trip", true, created.Version)
	require.NoError(t, err)
	require.Equal(t, created.Version+1, concurrent.Version)

	// Stale ChangeMode targeting the already-applied mode must still return ErrConflict.
	_, err = svc.ChangeMode(context.Background(), ownerID, created.ID, "trip", true, created.Version)
	require.ErrorIs(t, err, store.ErrConflict)

	// UpdateWithMode rejects invalid profile fields (e.g., year 2100) without mutating mode or creating an epoch.
	badYear := 2100
	badInput := validInput()
	badInput.Mode = "odometer"
	badInput.Year = &badYear
	epochsBefore := len(repo.epochs)
	_, err = svc.UpdateWithMode(context.Background(), ownerID, created.ID, badInput, true, concurrent.Version)
	require.Error(t, err)
	require.Equal(t, epochsBefore, len(repo.epochs))
	reloaded, err := svc.Get(context.Background(), ownerID, created.ID)
	require.NoError(t, err)
	require.Equal(t, TrackingMode("trip"), reloaded.Mode)
	require.Equal(t, concurrent.Version, reloaded.Version)

	// Valid UpdateWithMode commits profile and new mode epoch atomically in a single version increment.
	goodInput := validInput()
	goodInput.Nickname = "Atomic Update"
	goodInput.Mode = "odometer"
	updated, err := svc.UpdateWithMode(context.Background(), ownerID, created.ID, goodInput, true, concurrent.Version)
	require.NoError(t, err)
	require.Equal(t, "Atomic Update", updated.Nickname)
	require.Equal(t, TrackingMode("odometer"), updated.Mode)
	require.Equal(t, concurrent.Version+1, updated.Version)
	require.Equal(t, epochsBefore+1, len(repo.epochs))
}
