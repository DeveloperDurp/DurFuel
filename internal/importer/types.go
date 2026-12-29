package importer

import (
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

const (
	statusPending  = "pending"
	statusAccepted = "accepted"
	statusRejected = "rejected"
	statusComplete = "completed"
)

// Options configures staging lifetime and CSV bounds.
type Options struct {
	Clock clock.Clock
	CSV   csvio.Options
	TTL   time.Duration
}

// Preview contains the staged batch, row diagnostics, and parser advisories.
type Preview struct {
	Report   csvio.Report
	Batch    store.ImportBatch
	RowCount int
	Rejected int
}

// Row is one preview row diagnostic.
type Row struct {
	Status string
	Error  string
	Number int32
}

// RowSink receives one persisted preview diagnostic.
type RowSink func(Row) error

// CommitResult reports the committed batch and row count.
type CommitResult struct {
	BatchID uuid.UUID
	Rows    int
}
