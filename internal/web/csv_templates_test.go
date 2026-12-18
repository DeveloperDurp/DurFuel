package web

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
)

func TestCSVTemplates_render_all_templ_views(t *testing.T) {
	expires := time.Date(2026, 8, 23, 13, 0, 0, 0, time.UTC)
	props := ui.CSVPageProps{
		Title:     "Import and export",
		CSRF:      "csrf-token",
		VehicleID: uuid.New(),
		Message:   "CSV problem",
		Preview: &importer.Preview{
			Batch: store.ImportBatch{
				ID:         uuid.New(),
				Filename:   "records.csv",
				ExpiresAt:  &expires,
				RowVersion: 1,
			},
			RowCount: 2,
		},
	}

	var pageBuf, previewBuf, errBuf bytes.Buffer
	if err := ui.CSVPage(props).Render(context.Background(), &pageBuf); err != nil {
		t.Fatalf("CSVPage render failed: %v", err)
	}
	if err := ui.CSVPreviewFragment(props).Render(context.Background(), &previewBuf); err != nil {
		t.Fatalf("CSVPreviewFragment render failed: %v", err)
	}
	if err := ui.CSVErrorFragment(props).Render(context.Background(), &errBuf); err != nil {
		t.Fatalf("CSVErrorFragment render failed: %v", err)
	}
	if !strings.Contains(pageBuf.String(), "Import and export") ||
		!strings.Contains(previewBuf.String(), "records.csv") ||
		!strings.Contains(errBuf.String(), "CSV problem") {
		t.Fatal("rendered CSV templ views did not include expected content")
	}
}
