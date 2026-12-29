package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

// Service owns transactional CSV import workflows.
type Service struct {
	store   *store.Store
	options Options
}

// New creates an importer with bounded CSV parsing and staged-batch expiry.
func New(database *store.Store, options Options) (*Service, error) {
	if options.TTL <= 0 {
		return nil, errors.New("importer: ttl must be positive")
	}
	if options.Clock == nil {
		options.Clock = clock.System{}
	}
	return &Service{store: database, options: options}, nil
}

// Preview stages parsed rows without creating fuel entries.
func (s *Service) Preview(
	ctx context.Context, ownerID uuid.UUID, filename string, source io.Reader,
) (Preview, error) {
	if s.store == nil {
		return Preview{}, ErrUnavailable
	}
	now := s.options.Clock.Now().UTC()
	storedFilename := filepath.Base(filename)
	if storedFilename == "." || storedFilename == string(filepath.Separator) {
		storedFilename = "import.csv"
	}
	expires := now.Add(s.options.TTL)
	batch, err := s.store.CreateImportBatch(ctx, store.ImportBatch{
		ID: uuid.New(), UserID: ownerID, Filename: storedFilename,
		Status: statusPending, ExpiresAt: &expires,
	})
	if err != nil {
		return Preview{}, fmt.Errorf("create import batch: %w", err)
	}
	preview := Preview{Batch: batch}
	report, parseErr := csvio.Parse(ctx, source, s.options.CSV, func(record csvio.Record) error {
		rowNumber, numberErr := checkedRowNumber(preview.RowCount + 2)
		if numberErr != nil {
			return numberErr
		}
		input, mapErr := entryInput(record, int(rowNumber))
		if mapErr != nil {
			return mapErr
		}
		raw, encodeErr := json.Marshal(input)
		if encodeErr != nil {
			return fmt.Errorf("encode staged row: %w", encodeErr)
		}
		staged := store.ImportRow{
			ID: uuid.New(), BatchID: batch.ID, RowNumber: rowNumber,
			RawData: raw, Status: statusAccepted,
		}
		if _, addErr := s.store.AddImportRow(ctx, ownerID, staged); addErr != nil {
			return addErr
		}
		preview.RowCount++
		return nil
	})
	preview.Report = report
	if parseErr != nil {
		var rowErr *csvio.RowError
		if errors.As(parseErr, &rowErr) {
			rowNumber, numberErr := checkedRowNumber(rowErr.Row)
			if numberErr != nil {
				cleanupErr := s.store.DeleteImportBatch(ctx, ownerID, batch.ID)
				return Preview{}, errors.Join(numberErr, cleanupErr)
			}
			errorText := rowErr.Error()
			preview.RowCount++
			preview.Rejected++
			staged := store.ImportRow{
				ID: uuid.New(), BatchID: batch.ID, RowNumber: rowNumber,
				RawData: []byte("null"), Status: statusRejected, ErrorDetail: &errorText,
			}
			_, addErr := s.store.AddImportRow(ctx, ownerID, staged)
			if addErr != nil {
				cleanupErr := s.store.DeleteImportBatch(ctx, ownerID, batch.ID)
				return Preview{}, errors.Join(fmt.Errorf("stage invalid row: %w", addErr), cleanupErr)
			}
			return preview, nil
		}
		cleanupErr := s.store.DeleteImportBatch(ctx, ownerID, batch.ID)
		return Preview{}, errors.Join(fmt.Errorf("parse import csv: %w", parseErr), cleanupErr)
	}
	return preview, nil
}

// StreamRows streams persisted preview diagnostics without materializing them.
func (s *Service) StreamRows(ctx context.Context, ownerID, batchID uuid.UUID, sink RowSink) error {
	if s.store == nil {
		return ErrUnavailable
	}
	if sink == nil {
		return errors.New("stream preview rows: nil sink")
	}
	if _, err := s.store.GetImportBatch(ctx, ownerID, batchID); err != nil {
		return fmt.Errorf("stream preview rows: %w", err)
	}
	query := store.ImportQuery{OwnerID: ownerID, BatchID: batchID}
	return s.store.StreamImportRows(ctx, query, func(row store.ImportRow) error {
		diagnostic := Row{Number: row.RowNumber, Status: row.Status}
		if row.ErrorDetail != nil {
			diagnostic.Error = *row.ErrorDetail
		}
		return sink(diagnostic)
	})
}

// Confirm atomically commits a still-current, owner-owned preview batch.
func (s *Service) Confirm(
	ctx context.Context, ownerID, batchID uuid.UUID, version int64,
) (CommitResult, error) {
	if s.store == nil {
		return CommitResult{}, ErrUnavailable
	}
	batch, err := s.store.GetImportBatch(ctx, ownerID, batchID)
	if err != nil {
		return CommitResult{}, fmt.Errorf("confirm import: %w", err)
	}
	if batch.Status != statusPending {
		return CommitResult{}, ErrStale
	}
	if !s.options.Clock.Now().UTC().Before(*batch.ExpiresAt) {
		if deleteErr := s.store.DeleteImportBatch(ctx, ownerID, batchID); deleteErr != nil {
			return CommitResult{}, fmt.Errorf("expire import batch: %w", deleteErr)
		}
		return CommitResult{}, fmt.Errorf("confirm import: %w", ErrExpired)
	}
	var result CommitResult
	err = s.store.InTransaction(ctx, func(txctx context.Context, tx *store.Store) error {
		rows, commitErr := s.commitTransaction(txctx, tx, ownerID, batchID, version)
		result.Rows = rows
		return commitErr
	})
	if err != nil {
		return CommitResult{}, fmt.Errorf("confirm import: %w", err)
	}
	result.BatchID = batchID
	return result, nil
}

// Cancel removes an owner-owned staged batch and its rows.
func (s *Service) Cancel(ctx context.Context, ownerID, batchID uuid.UUID) error {
	if s.store == nil {
		return ErrUnavailable
	}
	return s.store.DeleteImportBatch(ctx, ownerID, batchID)
}

// A preview staged before the format change contains a JSON string of CSV.
func stagedInput(ctx context.Context, row store.ImportRow) (store.EntryInput, error) {
	var input store.EntryInput
	if len(row.RawData) > 0 && row.RawData[0] == '"' {
		var source string
		if err := json.Unmarshal(row.RawData, &source); err != nil {
			return input, err
		}
		_, err := csvio.Parse(ctx, strings.NewReader(source), csvio.DefaultOptions(), func(record csvio.Record) error {
			var mapErr error
			input, mapErr = entryInput(record, int(row.RowNumber))
			return mapErr
		})
		return input, err
	}
	err := json.Unmarshal(row.RawData, &input)
	return input, err
}

func checkedRowNumber(value int) (int32, error) {
	if value < 1 || value > math.MaxInt32 {
		return 0, fmt.Errorf("invalid import row number %d", value)
	}
	return int32(value), nil
}

func (s *Service) commitTransaction(
	ctx context.Context, tx *store.Store, ownerID, batchID uuid.UUID, version int64,
) (int, error) {
	batch, err := tx.GetImportBatch(ctx, ownerID, batchID)
	if err != nil {
		return 0, err
	}
	if batch.Status != statusPending || batch.RowVersion != version {
		return 0, ErrStale
	}
	if !s.options.Clock.Now().UTC().Before(*batch.ExpiresAt) {
		return 0, ErrExpired
	}
	claimErr := tx.UpdateImportBatch(ctx, ownerID, batchID, "processing", nil, version)
	if claimErr != nil {
		return 0, fmt.Errorf("claim import batch: %w", claimErr)
	}
	committed, err := commitRows(ctx, tx, store.ImportQuery{OwnerID: ownerID, BatchID: batchID})
	if err != nil {
		return 0, err
	}
	if clearErr := tx.DeleteImportRows(ctx, ownerID, batchID); clearErr != nil {
		return 0, clearErr
	}
	completed := s.options.Clock.Now().UTC()
	completeErr := tx.UpdateImportBatch(ctx, ownerID, batchID, statusComplete, &completed, version+1)
	if completeErr != nil {
		return 0, fmt.Errorf("complete import batch: %w", completeErr)
	}
	return committed, nil
}

func commitRows(ctx context.Context, tx *store.Store, query store.ImportQuery) (int, error) {
	committed := 0
	streamErr := tx.StreamImportRows(ctx, query, func(row store.ImportRow) error {
		if row.Status != statusAccepted {
			return ErrInvalid
		}
		input, err := stagedInput(ctx, row)
		if err != nil {
			return fmt.Errorf("decode staged row %d: %w", row.RowNumber, err)
		}
		input.ID, input.UserID = uuid.New(), query.OwnerID
		entryContext, ctxErr := tx.LockImportVehicle(ctx, query.OwnerID, input.VehicleID)
		if ctxErr != nil {
			return fmt.Errorf("resolve vehicle epoch row %d: %w", row.RowNumber, ctxErr)
		}
		if input.VehicleMode != entryContext.Mode {
			return fmt.Errorf("row %d: vehicle tracking mode mismatch: %w", row.RowNumber, ErrInvalid)
		}
		input.EpochID = entryContext.EpochID
		_, createErr := tx.CreateEntry(ctx, input)
		if createErr != nil {
			return fmt.Errorf("commit row %d: %w", row.RowNumber, createErr)
		}
		committed++
		return nil
	})
	if streamErr != nil {
		return 0, streamErr
	}
	return committed, nil
}
