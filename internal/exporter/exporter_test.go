// Package exporter tests deterministic CSV download behavior.
package exporter

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestFilename_is_safe_and_deterministic(t *testing.T) {
	// Given
	vehicle := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	// When
	filename := Filename(vehicle, "2026-01-01", "2026-01-31")

	// Then
	require.Equal(t, "fuel-11111111-1111-1111-1111-111111111111-2026-01-01-to-2026-01-31.csv", filename)
}

func TestContentDisposition_uses_exact_safe_attachment_filename(t *testing.T) {
	// Given
	vehicle := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	// When
	header := ContentDisposition(vehicle, "2026-01-01", "2026-01-31")

	// Then
	require.Equal(t, `attachment; filename="fuel-11111111-1111-1111-1111-111111111111-2026-01-01-to-2026-01-31.csv"`, header)
}

func TestStream_requires_a_store(t *testing.T) {
	// Given
	service := New(nil)
	owner := uuid.New()
	vehicle := uuid.New()

	// When
	err := service.Stream(context.Background(), owner, vehicle, DateRange{}, io.Discard)

	// Then
	require.EqualError(t, err, "exporter: store unavailable")
}

func TestRecordFor_preserves_raw_text_and_vehicle_modes(t *testing.T) {
	currency, notes, amount, unit := "USD", "'=note", "12", "mi"
	entry := store.ExportEntry{
		VehicleID: uuid.New(), VehicleName: "'98 Civic", Notes: &notes,
		OccurredAt: time.Date(2026, 8, 23, 0, 15, 0, 0, time.FixedZone("NPT", 20700)),
		Currency:   &currency, FillStatus: "missed", VehicleMode: "trip", DistanceInput: &amount, DistanceUnit: &unit,
	}
	record, err := recordFor(entry)
	require.NoError(t, err)
	require.Equal(t, entry.VehicleName, record.VehicleName)
	require.Equal(t, 345, record.OffsetMinutes)
	require.Equal(t, notes, record.Notes)
	require.Equal(t, csvio.TrackingDistance, record.TrackingMode)
	require.NotNil(t, record.Distance)
	require.Equal(t, amount, record.Distance.String())
	require.Equal(t, unit, record.Distance.Unit().String())
	require.Nil(t, record.Odometer)

	entry.VehicleMode, entry.DistanceInput, entry.DistanceUnit = "none", nil, nil
	record, err = recordFor(entry)
	require.NoError(t, err)
	require.Equal(t, csvio.TrackingNone, record.TrackingMode)
	require.Nil(t, record.Distance)
	require.Nil(t, record.Odometer)
}
