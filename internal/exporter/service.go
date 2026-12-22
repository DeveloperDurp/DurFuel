package exporter

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

// DateRange is a half-open occurrence-time range.
type DateRange struct {
	From  time.Time
	Until time.Time
}

// Service exports owner-scoped fuel entries.
type Service struct{ store *store.Store }

// New creates an exporter backed by the supplied store.
func New(database *store.Store) *Service { return &Service{store: database} }

// Filename returns a filesystem-safe download name.
func Filename(vehicleID uuid.UUID, from, until string) string {
	return "fuel-" + vehicleID.String() + "-" + safePart(from) + "-to-" + safePart(until) + ".csv"
}

// ContentDisposition returns the download disposition header value.
func ContentDisposition(vehicleID uuid.UUID, from, until string) string {
	return `attachment; filename="` + Filename(vehicleID, from, until) + `"`
}

// Stream writes a deterministic CSV without exposing storage paths.
func (s *Service) Stream(
	ctx context.Context, ownerID, vehicleID uuid.UUID,
	dateRange DateRange, destination io.Writer,
) error {
	if s.store == nil {
		return errors.New("exporter: store unavailable")
	}
	stream, err := csvio.NewStream(destination)
	if err != nil {
		return err
	}
	index := 0
	query := store.ExportQuery{OwnerID: ownerID, VehicleID: vehicleID, From: dateRange.From, Until: dateRange.Until}
	err = s.store.StreamExportEntries(ctx, query, func(entry store.ExportEntry) error {
		record, mapErr := recordFor(ctx, entry)
		if mapErr != nil {
			return fmt.Errorf("export row %d: %w", index+2, mapErr)
		}
		if writeErr := stream.Write(ctx, record); writeErr != nil {
			return fmt.Errorf("write export row %d: %w", index+2, writeErr)
		}
		index++
		return nil
	})
	if err != nil {
		return fmt.Errorf("stream export entries: %w", err)
	}
	return stream.Close()
}

func recordFor(ctx context.Context, entry store.ExportEntry) (csvio.Record, error) {
	if entry.Currency == nil {
		return csvio.Record{}, fmt.Errorf("entry %s has no currency", entry.ID)
	}
	row := make([]string, 22)
	row[0], row[1], row[2] = csvio.SchemaVersion, entry.VehicleID.String(), entry.VehicleName
	row[3] = entry.OccurredAt.Format(time.RFC3339Nano)
	row[4] = entry.OccurredAt.Format("2006-01-02")
	_, offset := entry.OccurredAt.Zone()
	row[5] = strconv.Itoa(offset / 60)
	row[6] = entry.VehicleMode
	if entry.DistanceInput != nil {
		row[7], row[8] = *entry.DistanceInput, valueOrEmpty(entry.DistanceUnit)
	}
	if entry.VehicleMode == "odometer" {
		row[9], row[10] = row[7], row[8]
		row[7], row[8] = "", ""
	}
	row[11], row[12] = valueOrEmpty(entry.Volume), valueOrEmpty(entry.VolumeUnit)
	row[14], row[15], row[16] = valueOrEmpty(entry.UnitPrice), *entry.Currency, entry.FillStatus
	row[17] = ""
	row[18] = ""
	row[19] = ""
	row[20] = ""
	row[21] = valueOrEmpty(entry.Notes)
	record, err := parseRawRow(ctx, row)
	if err != nil {
		return csvio.Record{}, err
	}
	if len(entry.Tags) > 0 {
		record.Tags = make([]csvio.Text, 0, len(entry.Tags))
		for _, tag := range entry.Tags {
			record.Tags = append(record.Tags, csvio.NewText(tag))
		}
	}
	return record, nil
}

func parseRawRow(ctx context.Context, row []string) (csvio.Record, error) {
	var raw strings.Builder
	writer := csv.NewWriter(&raw)
	if err := writer.Write([]string{
		"schema_version", "vehicle_id", "vehicle_name", "occurrence_time", "local_date",
		"offset_minutes", "tracking_mode", "distance", "distance_unit", "odometer",
		"odometer_unit", "volume", "volume_unit", "total_price", "unit_price", "currency",
		"fill_status", "fuel_type", "station", "city_percentage", "tags", "notes",
	}); err != nil {
		return csvio.Record{}, err
	}
	if err := writer.Write(row); err != nil {
		return csvio.Record{}, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return csvio.Record{}, err
	}
	var result csvio.Record
	_, err := csvio.Parse(
		ctx, strings.NewReader(raw.String()), csvio.DefaultOptions(), func(record csvio.Record) error {
			result = record
			return nil
		})
	return result, err
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func safePart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "all"
	}
	return strings.Map(func(character rune) rune {
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '-' {
			return character
		}
		return '-'
	}, value)
}
