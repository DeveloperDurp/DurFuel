package csvio

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

const roundTripCSV = "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n" +
	"1,car-1,Commuter,2026-08-23T12:34:56-04:00,2026-08-23,-240,odometer,,,12000,km,40,l,60,1.5,USD,full,petrol,Station A,25,home|work,\"note with\nnewline\"\n"

func TestCSV_RoundTrip_preserves_typed_values_and_order(t *testing.T) {
	// Given
	var got []Record
	_, err := Parse(context.Background(), strings.NewReader(roundTripCSV), DefaultOptions(), func(record Record) error {
		got = append(got, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var exported bytes.Buffer
	if exportErr := Export(context.Background(), &exported, got); exportErr != nil {
		t.Fatal(exportErr)
	}
	var reparsed []Record
	_, err = Parse(context.Background(), bytes.NewReader(exported.Bytes()), DefaultOptions(), func(record Record) error {
		reparsed = append(reparsed, record)
		return nil
	})
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(reparsed) != 1 || reparsed[0].VehicleID.String() != "car-1" || reparsed[0].Volume.String() != "40" || reparsed[0].Notes.String() != "note with\nnewline" {
		t.Fatalf("reparsed = %#v", reparsed)
	}
	if exported.String() != mustExport(t, got) {
		t.Fatal("export is not deterministic")
	}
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
	if !AsRowError(err, &rowErr) {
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

func TestCSV_Export_prefixes_formula_cells(t *testing.T) {
	// Given
	var records []Record
	_, err := Parse(context.Background(), strings.NewReader(roundTripCSV), DefaultOptions(), func(record Record) error {
		record.Station = NewText("=SUM(A1)")
		record.Notes = NewText("@not-a-formula")
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	// When
	err = Export(context.Background(), &output, records)

	// Then
	if err != nil || strings.Contains(output.String(), ",=SUM") || !strings.Contains(output.String(), ",'=SUM") || !strings.Contains(output.String(), ",'@not-a-formula") {
		t.Fatalf("output = %q, error = %v", output.String(), err)
	}
}

func TestCSV_Export_escapes_all_formula_prefixes_and_reimports_text(t *testing.T) {
	// Given
	var base Record
	_, err := Parse(context.Background(), strings.NewReader(roundTripCSV), DefaultOptions(), func(record Record) error {
		base = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"=", "+", "-", "@"} {
		t.Run(prefix, func(t *testing.T) {
			value := prefix + "payload"
			var output bytes.Buffer
			record := base
			record.Station = NewText(value)

			// When
			if exportErr := Export(context.Background(), &output, []Record{record}); exportErr != nil {
				t.Fatal(exportErr)
			}

			// Then
			if !strings.Contains(output.String(), ",'"+value) || strings.Contains(output.String(), ","+value) {
				t.Fatalf("unsafe output = %q", output.String())
			}
			var reparsed []Record
			if _, parseErr := Parse(context.Background(), &output, DefaultOptions(), func(record Record) error {
				reparsed = append(reparsed, record)
				return nil
			}); parseErr != nil || len(reparsed) != 1 || reparsed[0].Station.String() != value {
				t.Fatalf("reparsed station = %q, error = %v", reparsed[0].Station.String(), parseErr)
			}
		})
	}
}

func TestCSV_Parse_accepts_all_units_and_statuses(t *testing.T) {
	// Given
	inputs := []string{
		roundTripCSV,
		strings.Replace(strings.Replace(roundTripCSV, "odometer,,,12000,km", "distance,10,mi,,", 1), ",full,", ",partial,", 1),
		strings.Replace(strings.Replace(roundTripCSV, ",40,l,", ",40,gal_us,", 1), ",full,", ",missed,", 1),
		strings.Replace(strings.Replace(roundTripCSV, ",40,l,", ",40,gal_imp,", 1), ",full,", ",partial,", 1),
	}
	// When
	for _, input := range inputs {
		var count int
		_, err := Parse(context.Background(), strings.NewReader(input), DefaultOptions(), func(Record) error { count++; return nil })
		// Then
		if err != nil || count != 1 {
			t.Fatalf("count = %d, error = %v", count, err)
		}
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

func TestCSV_MixedUnits_exportReimport_preserves_authoritative_values(t *testing.T) {
	// Given
	input := strings.NewReader(roundTripCSV)
	var original []Record
	_, err := Parse(context.Background(), input, DefaultOptions(), func(record Record) error {
		original = append(original, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var exported bytes.Buffer
	if exportErr := Export(context.Background(), &exported, original); exportErr != nil {
		t.Fatal(exportErr)
	}

	// When
	var reparsed []Record
	_, err = Parse(context.Background(), &exported, DefaultOptions(), func(record Record) error {
		reparsed = append(reparsed, record)
		return nil
	})

	// Then
	if err != nil || len(original) != len(reparsed) {
		t.Fatalf("reparsed count = %d, error = %v", len(reparsed), err)
	}
	for index := range original {
		if recordKey(original[index]) != recordKey(reparsed[index]) {
			t.Fatalf("record %d changed: %q != %q", index, recordKey(original[index]), recordKey(reparsed[index]))
		}
	}
}

func recordKey(record Record) string {
	return strings.Join([]string{
		record.VehicleID.String(), record.Occurrence.Time().Format("2006-01-02T15:04:05.999999999Z07:00"),
		record.TrackingMode.String(), distanceValue(record.Distance), distanceUnit(record.Distance),
		distanceValue(record.Odometer), distanceUnit(record.Odometer), volumeValue(record.Volume),
		volumeUnit(record.Volume), moneyValue(record.TotalPrice), moneyValue(record.UnitPrice),
		record.Currency.String(), record.Status.String(), record.CityPercent.String(), record.Station.String(),
		record.Notes.String(),
	}, "|")
}

func mustExport(t *testing.T, records []Record) string {
	t.Helper()
	var output bytes.Buffer
	if err := Export(context.Background(), &output, records); err != nil {
		t.Fatal(err)
	}
	return output.String()
}
