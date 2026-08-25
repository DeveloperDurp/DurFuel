// Package exporter tests deterministic CSV download behavior.
package exporter

import (
	"context"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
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

func TestService_stream_contract_accepts_context_and_writer(t *testing.T) {
	// Given
	service := New(nil)
	owner := uuid.New()
	vehicle := uuid.New()

	// When
	err := service.Stream(context.Background(), owner, vehicle, DateRange{}, io.Discard)

	// Then
	require.Error(t, err)
}
