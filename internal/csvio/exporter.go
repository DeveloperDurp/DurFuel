package csvio

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

// Export streams records in stable order as canonical CSV.
func Export(ctx context.Context, destination io.Writer, records []Record) error {
	stream, err := NewStream(destination)
	if err != nil {
		return err
	}
	for index, record := range records {
		writeErr := stream.Write(ctx, record)
		if writeErr != nil {
			return fmt.Errorf("export csv row %d: %w", index+2, writeErr)
		}
	}
	return stream.Close()
}

// Stream writes a canonical CSV header followed by records.
type Stream struct {
	writer *csv.Writer
	closed bool
}

// NewStream writes the canonical header and returns a row-oriented CSV writer.
func NewStream(destination io.Writer) (*Stream, error) {
	writer := csv.NewWriter(destination)
	if err := writer.Write(columns); err != nil {
		return nil, fmt.Errorf("write csv headers: %w", err)
	}
	return &Stream{writer: writer}, nil
}

// Write appends one canonical record while honoring cancellation.
func (s *Stream) Write(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	row := []string{
		SchemaVersion, safeCell(record.VehicleID.String()), safeCell(record.VehicleName.String()),
		record.Occurrence.Time().Format("2006-01-02T15:04:05.999999999-07:00"), record.LocalDate.String(),
		strconv.Itoa(record.OffsetMinutes), record.TrackingMode.String(), distanceValue(record.Distance),
		distanceUnit(record.Distance), distanceValue(record.Odometer), distanceUnit(record.Odometer),
		volumeValue(record.Volume), volumeUnit(record.Volume), moneyValue(record.TotalPrice),
		moneyValue(record.UnitPrice), record.Currency.String(), record.Status.String(),
		safeCell(record.FuelType.String()), safeCell(record.Station.String()), decimalValue(record.CityPercent),
		safeCell(joinTags(record.Tags)), safeCell(record.Notes.String()),
	}
	return s.writer.Write(row)
}

// Close flushes the stream and returns any destination error.
func (s *Stream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	s.writer.Flush()
	if err := s.writer.Error(); err != nil {
		return fmt.Errorf("flush csv: %w", err)
	}
	return nil
}

func safeCell(value string) string {
	if value == "" {
		return value
	}
	if strings.ContainsRune("=+-@'", rune(value[0])) {
		return "'" + value
	}
	return value
}

func joinTags(tags []Text) string {
	values := make([]string, len(tags))
	for index, tag := range tags {
		values[index] = tag.String()
	}
	return strings.Join(values, "|")
}

func distanceValue(value *domain.Distance) string {
	if value == nil {
		return ""
	}
	return value.String()
}

func distanceUnit(value *domain.Distance) string {
	if value == nil {
		return ""
	}
	if value.Unit() == domain.Kilometers {
		return "km"
	}
	return "mi"
}

func volumeValue(value *domain.Volume) string {
	if value == nil {
		return ""
	}
	return value.String()
}

func volumeUnit(value *domain.Volume) string {
	if value == nil {
		return ""
	}
	switch value.Unit() {
	case domain.Liters:
		return "l"
	case domain.GallonsUS:
		return "gal_us"
	case domain.GallonsImperial:
		return "gal_imp"
	default:
		return ""
	}
}

func moneyValue(value *domain.Money) string {
	if value == nil {
		return ""
	}
	text := value.String()
	head, _, _ := strings.Cut(text, " ")
	return strings.TrimSpace(head)
}

func decimalValue(value *domain.Decimal) string {
	if value == nil {
		return ""
	}
	return value.String()
}
