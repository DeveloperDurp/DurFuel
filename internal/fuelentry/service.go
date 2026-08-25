// Package fuelentry provides owner-scoped fuel history mutations.
package fuelentry

import (
	"context"
	"math/big"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

// Service manages owner-scoped fuel-entry history.
type Service struct {
	repository Repository
	now        func() time.Time
}

// NewService constructs a fuel-entry service with an injected clock.
func NewService(repository Repository, now func() time.Time) *Service {
	return &Service{repository: repository, now: now}
}

// Create validates and persists one fuel entry.
func (s *Service) Create(ctx context.Context, ownerID, vehicleID uuid.UUID, input Input) (*Entry, error) {
	if contextual, ok := s.repository.(interface {
		GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error)
	}); ok {
		entryContext, contextErr := contextual.GetVehicleEntryContext(ctx, ownerID, vehicleID)
		if contextErr != nil {
			return nil, contextErr
		}
		if input.VehicleMode != entryContext.Mode {
			return nil, ErrEpochMismatch
		}
		input.EpochID = entryContext.EpochID
	}
	if err := s.validateChronology(ctx, ownerID, vehicleID, input); err != nil {
		return nil, err
	}
	duplicate, err := s.repository.DuplicateExists(ctx, ownerID, vehicleID, input.OccurredAt)
	if err != nil {
		return nil, err
	}
	if duplicate && !input.ConfirmDuplicate {
		return nil, ErrDuplicateConfirmationRequired
	}
	parsed, err := parseInput(ownerID, vehicleID, uuid.New(), input)
	if err != nil {
		return nil, err
	}
	var created store.Entry
	if input.Rollover {
		created, err = s.createRollover(ctx, parsed, input.VehicleMode, input.OccurredAt)
	} else {
		created, err = s.create(ctx, parsed)
	}
	if err != nil {
		return nil, err
	}
	result, recomputeErr := s.recomputeAffected(ctx, ownerID, vehicleID, input.VehicleMode)
	if recomputeErr != nil {
		return nil, recomputeErr
	}
	return &Entry{
		Entry:  created,
		Impact: impact(result, created.OccurredAt, s.now(), "history intervals were recomputed"),
	}, nil
}

func (s *Service) validateChronology(
	ctx context.Context, ownerID, vehicleID uuid.UUID, input Input,
) error {
	if input.VehicleMode != "odometer" || input.Distance == "" || input.Rollover {
		return nil
	}
	entries, err := s.repository.ListStatsInputs(
		ctx, ownerID, vehicleID, time.Time{},
		time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		return err
	}
	current, ok := new(big.Rat).SetString(input.Distance)
	if !ok {
		return ErrChronology
	}
	var previous *big.Rat
	for _, entry := range entries {
		if !entry.OccurredAt.Before(input.OccurredAt) {
			continue
		}
		if entry.DistanceInput == nil {
			continue
		}
		value, parsed := new(big.Rat).SetString(*entry.DistanceInput)
		if parsed && (previous == nil || value.Cmp(previous) > 0) {
			previous = value
		}
	}
	if previous != nil && current.Cmp(previous) < 0 {
		return ErrChronology
	}
	return nil
}

// Get returns an owner-scoped fuel entry.
func (s *Service) Get(ctx context.Context, ownerID, entryID uuid.UUID) (*Entry, error) {
	entry, err := s.repository.GetEntry(ctx, ownerID, entryID)
	if err != nil {
		return nil, err
	}
	return &Entry{Entry: entry}, nil
}

func (s *Service) UpdateByID(ctx context.Context, ownerID, entryID uuid.UUID, input Input, version int64) (*Entry, error) {
	entry, err := s.Get(ctx, ownerID, entryID)
	if err != nil {
		return nil, err
	}
	return s.Update(ctx, ownerID, entry.VehicleID, entryID, input, version)
}

func (s *Service) DeleteByID(ctx context.Context, ownerID, entryID uuid.UUID, version int64) (*Impact, error) {
	entry, err := s.Get(ctx, ownerID, entryID)
	if err != nil {
		return nil, err
	}
	return s.Delete(ctx, ownerID, entry.VehicleID, entryID, version)
}

// List returns a cursor page of owner-scoped fuel entries.
func (s *Service) List(
	ctx context.Context, ownerID, vehicleID uuid.UUID, cursor *store.Cursor, limit int32,
) (Page, error) {
	entries, err := s.repository.ListEntries(ctx, ownerID, vehicleID, cursor, limit)
	if err != nil {
		return Page{}, err
	}
	page := Page{Entries: make([]Entry, 0, len(entries))}
	for _, entry := range entries {
		page.Entries = append(page.Entries, Entry{Entry: entry})
	}
	if len(entries) == int(limit) && len(entries) > 0 {
		last := entries[len(entries)-1]
		page.NextCursor = &store.Cursor{OccurredAt: last.OccurredAt, ID: last.ID}
	}
	return page, nil
}

// Update changes an entry under row-version and epoch preconditions.
func (s *Service) Update(
	ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, input Input, version int64,
) (*Entry, error) {
	if err := s.enforceEpoch(ctx, ownerID, vehicleID, entryID, &input); err != nil {
		return nil, err
	}
	parsed, err := parseInput(ownerID, vehicleID, entryID, input)
	if err != nil {
		return nil, err
	}
	updated, err := s.update(ctx, parsed, version)
	if err != nil {
		return nil, err
	}
	result, recomputeErr := s.recomputeAffected(ctx, ownerID, vehicleID, input.VehicleMode)
	if recomputeErr != nil {
		return nil, recomputeErr
	}
	return &Entry{
		Entry:  updated,
		Impact: impact(result, updated.OccurredAt, s.now(), "history intervals were recomputed"),
	}, nil
}

// Delete removes an entry and returns recalculation impact metadata.
func (s *Service) Delete(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64) (*Impact, error) {
	input := Input{}
	if err := s.enforceEpoch(ctx, ownerID, vehicleID, entryID, &input); err != nil {
		return nil, err
	}
	entry, err := s.delete(ctx, ownerID, vehicleID, entryID, version)
	if err != nil {
		return nil, err
	}
	result, recomputeErr := s.recomputeAffected(ctx, ownerID, vehicleID, entry.VehicleMode)
	if recomputeErr != nil {
		return nil, recomputeErr
	}
	resultImpact := impact(result, entry.OccurredAt, s.now(), "history intervals were recomputed")
	return &resultImpact, nil
}

func (s *Service) create(ctx context.Context, input store.EntryInput) (store.Entry, error) {
	if transactional, ok := s.repository.(interface {
		CreateEntryTransactional(context.Context, store.EntryInput) (store.Entry, error)
	}); ok {
		return transactional.CreateEntryTransactional(ctx, input)
	}
	return s.repository.CreateEntry(ctx, input)
}

func (s *Service) createRollover(
	ctx context.Context, input store.EntryInput, mode string, startedAt time.Time,
) (store.Entry, error) {
	if transactional, ok := s.repository.(interface {
		CreateEntryRolloverTransactional(context.Context, store.EntryInput, string, time.Time) (store.Entry, error)
	}); ok {
		return transactional.CreateEntryRolloverTransactional(ctx, input, mode, startedAt)
	}
	return store.Entry{}, ErrEpochMismatch
}

func (s *Service) enforceEpoch(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, input *Input) error {
	contextual, contextOK := s.repository.(interface {
		GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error)
	})
	entries, entryOK := s.repository.(interface {
		GetEntryEpoch(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error)
	})
	if !contextOK || !entryOK {
		return nil
	}
	current, err := contextual.GetVehicleEntryContext(ctx, ownerID, vehicleID)
	if err != nil {
		return err
	}
	entryEpoch, err := entries.GetEntryEpoch(ctx, ownerID, entryID)
	if err != nil {
		return err
	}
	if current.EpochID != entryEpoch {
		return ErrEpochMismatch
	}
	input.EpochID = current.EpochID
	input.VehicleMode = current.Mode
	return nil
}

func (s *Service) update(ctx context.Context, input store.EntryInput, version int64) (store.Entry, error) {
	if transactional, ok := s.repository.(interface {
		UpdateEntryTransactional(context.Context, store.EntryInput, int64) (store.Entry, error)
	}); ok {
		return transactional.UpdateEntryTransactional(ctx, input, version)
	}
	return s.repository.UpdateEntryAndGet(ctx, input, version)
}

func (s *Service) delete(
	ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64,
) (store.Entry, error) {
	if transactional, ok := s.repository.(interface {
		DeleteEntryTransactional(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int64) (store.Entry, error)
	}); ok {
		return transactional.DeleteEntryTransactional(ctx, ownerID, vehicleID, entryID, version)
	}
	return s.repository.DeleteEntryAndGet(ctx, ownerID, vehicleID, entryID, version)
}
