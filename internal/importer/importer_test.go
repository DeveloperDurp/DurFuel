package importer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
)

func TestCheckedRowNumber_rejects_values_outside_int32_range(t *testing.T) {
	// Given
	tests := []struct {
		name  string
		value int
		valid bool
	}{
		{name: "below", value: minInt32 - 1},
		{name: "at minimum", value: minInt32, valid: true},
		{name: "at maximum", value: maxInt32, valid: true},
		{name: "above", value: maxInt32 + 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// When
			got, err := checkedRowNumber(test.value)

			// Then
			if test.valid {
				require.NoError(t, err)
				require.Equal(t, int64(test.value), int64(got))
				return
			}
			require.Error(t, err)
			require.ErrorIs(t, err, ErrRowNumberOutOfRange)
			var rowErr *RowNumberError
			require.True(t, errors.As(err, &rowErr))
			require.Equal(t, test.value, rowErr.Value)
		})
	}
}

func TestPreview_contract_compiles_for_owner_bound_workflow(t *testing.T) {
	// Given
	service, err := New(nil, Options{TTL: time.Hour, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	owner := uuid.New()

	// When
	_, err = service.Preview(context.Background(), owner, "fuel.csv", strings.NewReader(""))

	// Then
	require.Error(t, err)
}

func TestPreview_options_keep_expiry_explicit(t *testing.T) {
	// Given
	options := Options{TTL: time.Hour, CSV: csvio.DefaultOptions()}

	// When
	service, err := New(nil, options)

	// Then
	require.NoError(t, err)
	require.NotNil(t, service)
}
