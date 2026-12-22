package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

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
		options.Clock = wallClock{}
	}
	if options.CSV.Limits.MaxRows == 0 {
		options.CSV = csvio.DefaultOptions()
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
		if _, tagErr := normalizeRecordTags(record.Tags); tagErr != nil {
			return &csvio.RowError{Row: int(rowNumber), Field: "tags", Code: "invalid_tags", Err: tagErr}
		}
		raw, exportErr := recordCSV(ctx, record)
		if exportErr != nil {
			return exportErr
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
		if csvio.AsRowError(parseErr, &rowErr) {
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
	if sink == nil {
		return errors.New("stream preview rows: nil sink")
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

// Expire removes a batch only after its injected clock reaches its deadline.
func (s *Service) Expire(ctx context.Context, ownerID, batchID uuid.UUID) error {
	if s.store == nil {
		return ErrUnavailable
	}
	batch, err := s.store.GetImportBatch(ctx, ownerID, batchID)
	if err != nil {
		return err
	}
	if s.options.Clock.Now().UTC().Before(*batch.ExpiresAt) {
		return nil
	}
	return s.store.DeleteImportBatch(ctx, ownerID, batchID)
}

func recordCSV(ctx context.Context, record csvio.Record) ([]byte, error) {
	var raw strings.Builder
	if err := csvio.Export(ctx, &raw, []csvio.Record{record}); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(raw.String())
	if err != nil {
		return nil, fmt.Errorf("encode staged row: %w", err)
	}
	return encoded, nil
}

func parseStagedRecord(ctx context.Context, raw []byte) (csvio.Record, error) {
	var source string
	if err := json.Unmarshal(raw, &source); err != nil {
		return csvio.Record{}, fmt.Errorf("decode staged row: %w", err)
	}
	var record csvio.Record
	var err error
	_, err = csvio.Parse(ctx, strings.NewReader(source), csvio.DefaultOptions(), func(value csvio.Record) error {
		record = value
		return nil
	})
	return record, err
}

const (
	minInt32 = -1 << 31
	maxInt32 = 1<<31 - 1
)

func checkedRowNumber(value int) (int32, error) {
	if value < minInt32 || value > maxInt32 {
		return 0, &RowNumberError{Value: value}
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
	if !s.options.Clock.Now().UTC().Before(*batch.ExpiresAt) {
		return 0, ErrExpired
	}
	if batch.RowVersion != version {
		return 0, ErrStale
	}
	claimErr := tx.UpdateImportBatch(ctx, ownerID, batchID, "processing", nil, version)
	if claimErr != nil {
		return 0, fmt.Errorf("claim import batch: %w", claimErr)
	}
	committed, err := commitRows(ctx, tx, store.ImportQuery{OwnerID: ownerID, BatchID: batchID})
	if err != nil {
		return 0, err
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
		if row.Status == statusRejected {
			return ErrInvalid
		}
		record, err := parseStagedRecord(ctx, row.RawData)
		if err != nil {
			return fmt.Errorf("reparse row %d: %w", row.RowNumber, err)
		}
		input, err := entryInput(query.OwnerID, record)
		if err != nil {
			return fmt.Errorf("map row %d: %w", row.RowNumber, err)
		}
		entryContext, ctxErr := tx.GetVehicleEntryContext(ctx, query.OwnerID, input.VehicleID)
		if ctxErr != nil && !errors.Is(ctxErr, store.ErrNotFound) {
			return fmt.Errorf("resolve vehicle epoch row %d: %w", row.RowNumber, ctxErr)
		}
		if ctxErr == nil {
			input.EpochID = entryContext.EpochID
		}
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
