package importer

import (
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

const (
	statusPending  = "pending"
	statusAccepted = "accepted"
	statusRejected = "rejected"
	statusComplete = "completed"
)

// Clock supplies the current UTC time for expiry decisions.
type Clock interface{ Now() time.Time }

// Options configures staging lifetime and CSV bounds.
//
//nolint:govet // public option order groups lifetime, parser, and clock settings.
type Options struct {
	TTL   time.Duration
	CSV   csvio.Options
	Clock Clock
}

// Preview contains the staged batch, row diagnostics, and parser advisories.
//
//nolint:govet // preview order mirrors the service response contract.
type Preview struct {
	Batch    store.ImportBatch
	Report   csvio.Report
	RowCount int
	Rejected int
}

// Row is one preview row diagnostic.
//
//nolint:govet // row order is the diagnostic wire shape.
type Row struct {
	Number int32
	Status string
	Error  string
}

// RowSink receives one persisted preview diagnostic.
type RowSink func(Row) error

// CommitResult reports the committed batch and row count.
type CommitResult struct {
	BatchID uuid.UUID
	Rows    int
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now().UTC() }
