package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestVehicleService_postgres_profile_epoch_lifecycle_and_history(t *testing.T) {
	fixture := newStoreFixture(t)
	service := vehicle.NewService(fixture.pool, func() time.Time { return time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC) })

	// Given an owner creates a liquid-fuel vehicle and a raw historical entry.
	created, err := service.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	_, err = fixture.pool.CreateEntry(context.Background(), store.EntryInput{ID: uuid.New(), UserID: fixture.owner, VehicleID: created.ID, OccurredAt: time.Now().UTC(), FillStatus: "full", VehicleMode: "odometer", DistanceInput: stringValue("100"), DistanceUnit: stringValue("mi"), Volume: stringValue("10"), VolumeUnit: stringValue("gal_us"), UnitPrice: stringValue("3"), Currency: stringValue("USD")})
	require.NoError(t, err)

	// When display preferences change without changing tracking mode.
	updatedInput := integrationVehicleInput()
	updatedInput.DistanceUnit = "km"
	updatedInput.VolumeUnit = "l"
	updatedInput.EconomyUnit = "volume_per_distance"
	updated, err := service.Update(context.Background(), fixture.owner, created.ID, updatedInput, created.Version)

	// Then the profile changes, but the stored entry remains raw.
	require.NoError(t, err)
	require.Equal(t, vehicle.DistanceUnitKM, updated.DistanceUnit)
	var distance, distanceUnit, volumeUnit string
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT distance_input::text,distance_unit,volume_unit FROM fuel_entries WHERE vehicle_id=$1", created.ID).Scan(&distance, &distanceUnit, &volumeUnit)
	require.NoError(t, err)
	require.Equal(t, "100.000000", distance)
	require.Equal(t, "mi", distanceUnit)
	require.Equal(t, "gal_us", volumeUnit)

	// When the owner confirms a tracking-mode change.
	changed, err := service.ChangeMode(context.Background(), fixture.owner, created.ID, "trip", true, updated.Version)
	require.NoError(t, err)
	require.Equal(t, vehicle.TrackingModeTrip, changed.Mode)
	var epochCount int
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM vehicle_calculation_epochs WHERE vehicle_id=$1", created.ID).Scan(&epochCount)
	require.NoError(t, err)
	require.Equal(t, 2, epochCount)
}

func TestVehicleService_postgres_owner_and_confirmation_failures_are_safe(t *testing.T) {
	fixture := newStoreFixture(t)
	service := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	created, err := service.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)

	// Given an unconfirmed mode change and a foreign owner.
	_, confirmationErr := service.ChangeMode(context.Background(), fixture.owner, created.ID, "trip", false, created.Version)
	_, notFoundErr := service.Get(context.Background(), fixture.other, created.ID)

	// Then neither operation changes state or discloses ownership.
	require.ErrorIs(t, confirmationErr, vehicle.ErrConfirmationRequired)
	require.ErrorIs(t, notFoundErr, store.ErrNotFound)
	var mode string
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT mode FROM vehicles WHERE id=$1", created.ID).Scan(&mode)
	require.NoError(t, err)
	require.Equal(t, "odometer", mode)
	_, err = service.Update(context.Background(), fixture.owner, created.ID, integrationVehicleInput(), created.Version+1)
	require.ErrorIs(t, err, store.ErrConflict)
	require.NotErrorIs(t, err, vehicle.ErrConfirmationRequired)
}

func integrationVehicleInput() vehicle.Input {
	makeValue, modelValue, yearValue := "Make", "Model", 2020
	return vehicle.Input{Nickname: "Daily", Make: &makeValue, Model: &modelValue, Year: &yearValue, FuelType: "liquid", Currency: "USD", DistanceUnit: "mi", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume", Timezone: "UTC", Mode: "odometer"}
}

func TestVehicleService_postgres_optional_metadata_round_trips_as_null(t *testing.T) {
	fixture := newStoreFixture(t)
	service := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	input := integrationVehicleInput()
	input.Make = nil
	input.Model = nil
	input.Year = nil

	// Given a nickname-only vehicle.
	created, err := service.Create(context.Background(), fixture.owner, input)
	require.NoError(t, err)

	// When the profile is read back through the service and database.
	read, err := service.Get(context.Background(), fixture.owner, created.ID)
	require.NoError(t, err)
	var makeValue, modelValue *string
	var yearValue *int
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT make,model,model_year FROM vehicles WHERE id=$1", created.ID).Scan(&makeValue, &modelValue, &yearValue)

	// Then omitted metadata stays absent at both boundaries.
	require.NoError(t, err)
	require.Nil(t, read.Make)
	require.Nil(t, read.Model)
	require.Nil(t, read.Year)
	require.Nil(t, makeValue)
	require.Nil(t, modelValue)
	require.Nil(t, yearValue)
}

func fixedIntegrationClock() time.Time { return time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC) }

func stringPtr(value string) *string { return &value }
