package web

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type csvDownload struct {
	io.Writer
	started bool
}

func (out *csvDownload) Write(body []byte) (int, error) {
	out.started = true
	return out.Writer.Write(body)
}

func streamCSV(w http.ResponseWriter, disposition string, stream func(io.Writer) error) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", disposition)
	out := &csvDownload{Writer: w}
	if err := stream(out); err != nil {
		// A committed download cannot be replaced by an error page. Abort the response
		// so the client can distinguish a truncated file from a successful download.
		if out.started {
			panic(http.ErrAbortHandler)
		}
		w.Header().Del("Content-Disposition")
		w.Header().Del("Content-Type")
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, http.StatusText(status), status)
	}
}

func (routes *CSVRoutes) errorDownload(ctx context.Context, writer http.ResponseWriter, owner, batchID uuid.UUID) {
	streamCSV(writer, `attachment; filename="fueltracker-import-errors.csv"`, func(out io.Writer) error {
		output := csv.NewWriter(out)
		if err := output.Write([]string{"row", "status", "message"}); err != nil {
			return err
		}
		err := routes.config.Importer.StreamRows(ctx, owner, batchID, func(row importer.Row) error {
			if row.Error == "" {
				return nil
			}
			return output.Write([]string{strconv.Itoa(int(row.Number)), row.Status, row.Error})
		})
		if err != nil {
			return err
		}
		output.Flush()
		return output.Error()
	})
}

func csvDate(value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	return time.Parse("2006-01-02", value)
}

func csvErrorMessage(err error) string {
	var rowErr *csvio.RowError
	if errors.As(err, &rowErr) {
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

func writeTemplate(ctx context.Context, w http.ResponseWriter) {
	streamCSV(w, `attachment; filename="fueltracker-template.csv"`, func(out io.Writer) error {
		return csvio.Export(ctx, out, nil)
	})
}
