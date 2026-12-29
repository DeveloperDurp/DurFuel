package importer

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestCheckedRowNumber_bounds(t *testing.T) {
	for _, n := range []int{0, 1, math.MaxInt32, math.MaxInt32 + 1} {
		got, err := checkedRowNumber(n)
		if n == 0 || n > math.MaxInt32 {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, n, int(got))
	}
}

func TestPreview_and_stream_require_store(t *testing.T) {
	service, err := New(nil, Options{TTL: time.Hour})
	require.NoError(t, err)
	owner := uuid.New()
	_, err = service.Preview(t.Context(), owner, "fuel.csv", strings.NewReader(""))
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, service.StreamRows(t.Context(), owner, uuid.New(), func(Row) error { return nil }), ErrUnavailable)
}

func TestNew_requires_positive_ttl_and_preserves_partial_limits(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Hour} {
		_, err := New(nil, Options{TTL: ttl})
		require.Error(t, err)
	}
	options := Options{TTL: time.Hour, CSV: csvio.Options{Limits: csvio.Limits{MaxFileBytes: 123}}}
	service, err := New(nil, options)
	require.NoError(t, err)
	require.Equal(t, options.CSV, service.options.CSV)
}

func TestStagedInput_reads_legacy_preview(t *testing.T) {
	vehicle := uuid.New()
	var source strings.Builder
	require.NoError(t, csvio.Export(t.Context(), &source, nil))
	row := "1," + vehicle.String() + ",Truck,2026-08-23T12:00:00Z,2026-08-23,0,distance,12,mi,,,10,l,,,USD,full,petrol,Station,,,note\n"
	raw, err := json.Marshal(source.String() + row)
	require.NoError(t, err)
	input, err := stagedInput(t.Context(), store.ImportRow{RowNumber: 2, RawData: raw})
	require.NoError(t, err)
	require.Equal(t, vehicle, input.VehicleID)
	require.Equal(t, "trip", input.VehicleMode)
	require.Nil(t, input.Currency)
	require.Nil(t, input.UnitPrice)
}
