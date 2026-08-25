package web

import (
	"encoding/csv"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
)

const csvTemplateHeader = "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes," +
	"tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price," +
	"unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n"

func (routes *CSVRoutes) errorDownload(writer http.ResponseWriter, request *http.Request, owner, batchID uuid.UUID) {
	writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
	writer.Header().Set("Content-Disposition", `attachment; filename="fueltracker-import-errors.csv"`)
	output := csv.NewWriter(writer)
	if err := output.Write([]string{"row", "status", "message"}); err != nil {
		return
	}
	if err := routes.config.Importer.StreamRows(request.Context(), owner, batchID, func(row importer.Row) error {
		if row.Error == "" {
			return nil
		}
		return output.Write([]string{strconv.Itoa(int(row.Number)), row.Status, row.Error})
	}); err != nil {
		return
	}
	output.Flush()
}

func csvDate(value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	return time.Parse("2006-01-02", value)
}

func csvFilePart(reader *multipart.Reader) (*multipart.Part, string, error) {
	token := ""
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, token, errors.New("missing csv file")
		}
		if err != nil {
			return nil, token, err
		}
		if part.FormName() == "csrf_token" {
			value, readErr := io.ReadAll(io.LimitReader(part, 256))
			if readErr != nil {
				return nil, token, readErr
			}
			token = string(value)
			continue
		}
		if part.FormName() == "file" {
			return part, token, nil
		}
	}
}

func csvErrorMessage(err error) string {
	var rowErr *csvio.RowError
	if csvio.AsRowError(err, &rowErr) {
		return rowErr.Error()
	}
	if errors.Is(err, importer.ErrExpired) {
		return "This preview expired. Upload the CSV again to create a fresh review batch."
	}
	if errors.Is(err, importer.ErrStale) {
		return "This preview is no longer current. Reload it before confirming."
	}
	if errors.Is(err, importer.ErrInvalid) {
		return "This preview contains invalid rows and cannot be confirmed."
	}
	return "The CSV could not be previewed. Check the schema, units, and row errors."
}

func writeTemplate(writer http.ResponseWriter) {
	writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
	writer.Header().Set("Content-Disposition", `attachment; filename="fueltracker-template.csv"`)
	if _, err := writer.Write([]byte(csvTemplateHeader)); err != nil {
		return
	}
}

type csvLimitReader struct {
	source    io.Reader
	remaining int64
	exceeded  bool
}

func (reader *csvLimitReader) Read(buffer []byte) (int, error) {
	if reader.remaining == 0 {
		reader.exceeded = true
		return 0, io.EOF
	}
	if int64(len(buffer)) > reader.remaining {
		buffer = buffer[:int(reader.remaining)]
	}
	count, err := reader.source.Read(buffer)
	reader.remaining -= int64(count)
	if reader.remaining == 0 {
		reader.exceeded = true
	}
	return count, err
}
