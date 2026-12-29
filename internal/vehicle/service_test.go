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
	checkEnum(t, ParseFuelType, FuelTypeLiquid)
	checkEnum(t, ParseCurrency, "AUD", "CAD", "CHF", "CNY", CurrencyEUR, CurrencyGBP, "HKD", "INR", "JPY", "KRW", "NOK", "NZD", "SEK", "SGD", CurrencyUSD, "ZAR")
	checkEnum(t, ParseDistanceUnit, DistanceUnitKM, DistanceUnitMI)
	checkEnum(t, ParseVolumeUnit, VolumeUnitL, VolumeUnitUSGallons, VolumeUnitImperialGallons)
	checkEnum(t, ParseEconomyUnit, EconomyDistancePerVolume, EconomyVolumePerDistance)
	checkEnum(t, ParseTrackingMode, TrackingModeOdometer, TrackingModeTrip)
}

func checkEnum[T ~string](t *testing.T, parse func(string) (T, error), values ...T) {
	t.Helper()
	for _, want := range values {
		got, err := parse(string(want))
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	for _, bad := range []string{"", "invalid", " " + string(values[0])} {
		_, err := parse(bad)
		require.Error(t, err)
	}
}

func TestService_update_changes_display_preferences(t *testing.T) {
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
	retiredRead, readErr := svc.Get(t.Context(), ownerID, created.ID)
	require.NoError(t, readErr)
	require.True(t, retiredRead.Retired)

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
	profile.RowVersion = current.RowVersion + 1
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

func TestService_validatesTimezone(t *testing.T) {
	input := validInput()
	svc := NewService(newFakeRepository(), fixedClock)
	for _, zone := range []string{"", " ", "Local", " Local "} {
		input.Timezone = zone
		_, err := svc.Create(t.Context(), ownerID, input)
		require.Error(t, err, zone)
	}
	input.Timezone = " UTC "
	created, err := svc.Create(t.Context(), ownerID, input)
	require.NoError(t, err)
	require.Equal(t, "UTC", created.Timezone)
}

func TestService_updateChecksInputAndVersionBeforeConfirmation(t *testing.T) {
	svc := NewService(newFakeRepository(), fixedClock)
	input := validInput()
	created, err := svc.Create(t.Context(), ownerID, input)
	require.NoError(t, err)
	input.Mode = "unknown"
	_, err = svc.Update(t.Context(), ownerID, created.ID, input, created.Version)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrConfirmationRequired)
	input.Mode = "trip"
	_, err = svc.Update(t.Context(), ownerID, created.ID, input, created.Version+1)
	require.ErrorIs(t, err, store.ErrConflict)
	_, err = svc.Update(t.Context(), ownerID, created.ID, input, created.Version)
	require.ErrorIs(t, err, ErrConfirmationRequired)
}

func TestService_updateAdvancesVersionOnEveryWrite(t *testing.T) {
	svc := NewService(newFakeRepository(), fixedClock)
	current, err := svc.Create(t.Context(), ownerID, validInput())
	require.NoError(t, err)
	for range 2 {
		next, updateErr := svc.Update(t.Context(), ownerID, current.ID, validInput(), current.Version)
		require.NoError(t, updateErr)
		require.Equal(t, current.Version+1, next.Version)
		current = next
	}
}
