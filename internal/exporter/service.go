package exporter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/domain"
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
		record, mapErr := recordFor(entry)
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

func recordFor(entry store.ExportEntry) (csvio.Record, error) {
	if strings.TrimSpace(entry.VehicleName) == "" {
		return csvio.Record{}, errors.New("missing vehicle name")
	}
	id, err := domain.NewVehicleID(domain.RawID(entry.VehicleID.String()))
	if err != nil {
		return csvio.Record{}, err
	}
	currency, err := domain.NewCurrency(domain.RawCurrency(valueOrEmpty(entry.Currency)))
	if err != nil {
		return csvio.Record{}, err
	}
	occurrence, err := domain.NewOccurrenceTime(entry.OccurredAt)
	if err != nil {
		return csvio.Record{}, err
	}
	status, err := csvio.ParseFillStatus(entry.FillStatus)
	if err != nil {
		return csvio.Record{}, err
	}
	_, offsetSeconds := entry.OccurredAt.Zone()
	record := csvio.Record{
		VehicleID: id, VehicleName: entry.VehicleName, Occurrence: occurrence,
		LocalDate: csvio.LocalDateFromTime(entry.OccurredAt), OffsetMinutes: offsetSeconds / 60,
		Currency: currency, Status: status, Notes: valueOrEmpty(entry.Notes), Tags: entry.Tags,
	}
	if err = setMeasurement(&record, entry); err != nil {
		return csvio.Record{}, err
	}
	if entry.Volume != nil || status != csvio.FillMissed {
		unit, unitErr := domain.NewVolumeUnit(domain.RawUnit(valueOrEmpty(entry.VolumeUnit)))
		if unitErr != nil {
			return csvio.Record{}, unitErr
		}
		volume, volumeErr := domain.NewVolume(domain.RawDecimal(valueOrEmpty(entry.Volume)), unit)
		if volumeErr != nil {
			return csvio.Record{}, volumeErr
		}
		record.Volume = &volume
	}
	if entry.UnitPrice != nil {
		price, priceErr := domain.NewMoney(domain.RawDecimal(*entry.UnitPrice), currency)
		if priceErr != nil {
			return csvio.Record{}, priceErr
		}
		record.UnitPrice = &price
	}
	return record, nil
}

func setMeasurement(record *csvio.Record, entry store.ExportEntry) error {
	if entry.VehicleMode == "none" {
		record.TrackingMode = csvio.TrackingNone
		return nil
	}
	unit, err := domain.NewDistanceUnit(domain.RawUnit(valueOrEmpty(entry.DistanceUnit)))
	if err != nil {
		return err
	}
	distance, err := domain.NewDistance(domain.RawDecimal(valueOrEmpty(entry.DistanceInput)), unit)
	if err != nil {
		return err
	}
	switch entry.VehicleMode {
	case "trip":
		record.TrackingMode, record.Distance = csvio.TrackingDistance, &distance
	case "odometer":
		record.TrackingMode, record.Odometer = csvio.TrackingOdometer, &distance
	default:
		return fmt.Errorf("invalid vehicle mode %q", entry.VehicleMode)
	}
	return nil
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
