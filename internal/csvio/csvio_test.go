package csvio

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

const roundTripCSV = "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n" +
	"1,car-1,Commuter,2026-08-23T12:34:56-04:00,2026-08-23,-240,odometer,,,12000,km,40,l,60,1.5,USD,full,petrol,Station A,25,home|work,\"note with\nnewline\"\n"

func parseRecords(t *testing.T, input string) []Record {
	t.Helper()
	var records []Record
	_, err := Parse(t.Context(), strings.NewReader(input), DefaultOptions(), func(record Record) error {
		records = append(records, record)
		return nil
	})
	require.NoError(t, err)
	return records
}

func TestCSV_RoundTrip_preserves_typed_values_and_order(t *testing.T) {
	_, row, _ := strings.Cut(roundTripCSV, "\n")
	records := parseRecords(t, roundTripCSV+strings.Replace(row, "car-1", "car-2", 1))
	require.Len(t, records, 2)
	require.Equal(t, "car-1", records[0].VehicleID.String())
	require.NotNil(t, records[0].Volume)
	require.Equal(t, "40", records[0].Volume.String())
	require.Equal(t, "note with\nnewline", records[0].Notes)
	exported := mustExport(t, records)
	require.Equal(t, records, parseRecords(t, exported))
	require.Equal(t, exported, mustExport(t, records))
}

func TestCSV_Parse_accepts_bom_and_crlf(t *testing.T) {
	// Given
	input := "\ufeff" + strings.ReplaceAll(roundTripCSV, "\n", "\r\n")
	// When
	var count int
	_, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(Record) error {
		count++
		return nil
	})
	// Then
	if err != nil || count != 1 {
		t.Fatalf("count = %d, error = %v", count, err)
	}
}

func TestCSV_Parse_rejects_ambiguous_gallon_with_row_error(t *testing.T) {
	// Given
	input := strings.Replace(roundTripCSV, ",l,", ",gallon,", 1)
	// When
	_, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(Record) error { return nil })
	// Then
	var rowErr *RowError
	if !errors.As(err, &rowErr) {
		t.Fatalf("error = %v, want row error", err)
	}
	if rowErr == nil || rowErr.Row != 2 || rowErr.Field != "volume_unit" {
		t.Fatalf("error = %v", err)
	}
}

func TestCSV_Parse_rejects_blank_vehicle_name_without_sink_delivery(t *testing.T) {
	// Given
	input := strings.Replace(roundTripCSV, ",Commuter,", ",   ,", 1)
	sinkCalls := 0

	// When
	_, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(Record) error {
		sinkCalls++
		return nil
	})

	// Then
	var rowErr *RowError
	if !errors.As(err, &rowErr) {
		t.Fatalf("error = %v, want row error", err)
	}
	if rowErr == nil || rowErr.Row != 2 || rowErr.Field != "vehicle_name" || sinkCalls != 0 {
		t.Fatalf("error = %v, sink calls = %d", err, sinkCalls)
	}
}

func TestCSV_Export_preserves_numeric_UTC_offset(t *testing.T) {
	// Given
	input := strings.Replace(roundTripCSV, "2026-08-23T12:34:56-04:00,2026-08-23,-240", "2026-08-23T16:34:56+00:00,2026-08-23,0", 1)
	var records []Record
	_, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(record Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	// When
	if exportErr := Export(context.Background(), &output, records); exportErr != nil {
		t.Fatal(exportErr)
	}

	// Then
	if !strings.Contains(output.String(), "2026-08-23T16:34:56+00:00") {
		t.Fatalf("output = %q", output.String())
	}
	var reparsed []Record
	if _, parseErr := Parse(context.Background(), &output, DefaultOptions(), func(record Record) error {
		reparsed = append(reparsed, record)
		return nil
	}); parseErr != nil || len(reparsed) != 1 || len(records) != 1 || !reparsed[0].Occurrence.Time().Equal(records[0].Occurrence.Time()) {
		t.Fatalf("reparsed = %#v, error = %v", reparsed, parseErr)
	}
}

func TestCSV_Export_escapes_all_formula_prefixes_and_reimports_text(t *testing.T) {
	records := parseRecords(t, roundTripCSV)
	require.Len(t, records, 1)
	for _, prefix := range []string{"=", "+", "-", "@", "'"} {
		t.Run(prefix, func(t *testing.T) {
			value := prefix + "payload"
			record := records[0]
			record.VehicleName, record.FuelType, record.Station, record.Tags, record.Notes = value, value, value, []string{value}, value
			output := mustExport(t, []Record{record})
			require.Equal(t, 5, strings.Count(output, ",'"+value))
			require.Equal(t, []Record{record}, parseRecords(t, output))
		})
	}
}

func TestCSV_Parse_keeps_literal_apostrophes(t *testing.T) {
	records := parseRecords(t, strings.NewReplacer("Commuter", "'98 Civic", "Station A", "'", "car-1", "'car").Replace(roundTripCSV))
	require.Len(t, records, 1)
	require.Equal(t, "'98 Civic", records[0].VehicleName)
	require.Equal(t, "'car", records[0].VehicleID.String())
	require.Equal(t, "'", records[0].Station)
}

func TestCSV_Parse_accepts_all_units_and_statuses(t *testing.T) {
	for _, tc := range []struct {
		fields string
		mode   TrackingMode
		status FillStatus
		unit   domain.VolumeUnit
	}{
		{"odometer,,,12000,km,40,l,60,1.5,USD,full", TrackingOdometer, FillFull, domain.Liters},
		{"distance,10,mi,,,40,gal_us,60,1.5,USD,partial", TrackingDistance, FillPartial, domain.GallonsUS},
		{"distance,10,mi,,,40,gal_imp,60,1.5,USD,full", TrackingDistance, FillFull, domain.GallonsImperial},
		{"odometer,,,12000,km,,,,,USD,missed", TrackingOdometer, FillMissed, 0},
		{"none,,,,,,,,,USD,missed", TrackingNone, FillMissed, 0},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			records := parseRecords(t, strings.Replace(roundTripCSV, "odometer,,,12000,km,40,l,60,1.5,USD,full", tc.fields, 1))
			require.Len(t, records, 1)
			record := records[0]
			require.Equal(t, tc.mode, record.TrackingMode)
			require.Equal(t, tc.status, record.Status)
			switch tc.mode {
			case TrackingOdometer:
				require.NotNil(t, record.Odometer)
				require.Equal(t, domain.Kilometers, record.Odometer.Unit())
				require.Equal(t, "12000", record.Odometer.String())
				require.Nil(t, record.Distance)
			case TrackingDistance:
				require.NotNil(t, record.Distance)
				require.Equal(t, domain.Miles, record.Distance.Unit())
				require.Equal(t, "10", record.Distance.String())
				require.Nil(t, record.Odometer)
			case TrackingNone:
				require.Nil(t, record.Distance)
				require.Nil(t, record.Odometer)
			}
			if tc.status == FillMissed {
				require.Nil(t, record.Volume)
			} else {
				require.NotNil(t, record.Volume)
				require.Equal(t, tc.unit, record.Volume.Unit())
				require.Equal(t, "40", record.Volume.String())
			}
			require.Equal(t, records, parseRecords(t, mustExport(t, records)))
		})
	}
}

func TestCSV_invalid_enums_have_no_default_measurement(t *testing.T) {
	for _, invalid := range []uint8{0, 255} {
		require.Empty(t, TrackingMode(invalid).String())
		require.Empty(t, domain.DistanceUnit(invalid).String())
		require.Empty(t, domain.VolumeUnit(invalid).String())
	}
}

func TestCSV_Parse_reports_duplicate_advisory_without_dropping_row(t *testing.T) {
	// Given
	input := roundTripCSV + roundTripCSV[strings.Index(roundTripCSV, "1,car-1"):]
	// When
	report, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(Record) error { return nil })
	// Then
	if err != nil || report.Rows != 2 || len(report.Advisories) != 1 || report.Advisories[0].Row != 3 {
		t.Fatalf("report = %#v, error = %v", report, err)
	}
}

func mustExport(t *testing.T, records []Record) string {
	t.Helper()
	var output bytes.Buffer
	if err := Export(context.Background(), &output, records); err != nil {
		t.Fatal(err)
	}
	return output.String()
}
