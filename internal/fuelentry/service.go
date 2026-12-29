// Package fuelentry provides owner-scoped fuel history mutations.
package fuelentry

import (
	"context"
	"errors"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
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
	current, err := s.repository.GetVehicleEntryContext(ctx, ownerID, vehicleID)
	if err != nil {
		return nil, err
	}
	if current.Mode != input.VehicleMode {
		return nil, ErrEpochMismatch
	}
	input.EpochID = current.EpochID
	parsed, err := parseInput(ownerID, vehicleID, uuid.New(), input)
	if err != nil {
		return nil, err
	}
	if err = s.validateChronology(ctx, parsed, uuid.Nil, input.Rollover); err != nil {
		return nil, err
	}
	duplicate, err := s.repository.DuplicateExists(ctx, ownerID, vehicleID, input.OccurredAt)
	if err != nil {
		return nil, err
	}
	if duplicate && !input.ConfirmDuplicate {
		return nil, ErrDuplicateConfirmationRequired
	}
	var created store.Entry
	if input.Rollover {
		created, err = s.repository.CreateEntryRolloverTransactional(ctx, parsed, input.VehicleMode, input.OccurredAt)
	} else {
		created, err = s.repository.CreateEntryTransactional(ctx, parsed)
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
		Impact: impact(result, s.now()),
	}, nil
}

func storedDistance(rawDistance, unit string) (domain.Distance, error) {
	parsed, err := domain.NewDistanceUnit(domain.RawUnit(unit))
	if err != nil {
		return domain.Distance{}, err
	}
	return domain.NewDistance(domain.RawDecimal(rawDistance), parsed)
}

func canonicalOdometerKm(rawDistance, unit string) (*big.Rat, bool) {
	distance, err := storedDistance(rawDistance, unit)
	if err != nil {
		return nil, false
	}
	km, err := distance.ConvertTo(domain.Kilometers)
	return km.Value().Rat(), err == nil
}

func (s *Service) validateChronology(
	ctx context.Context, input store.EntryInput, excludeID uuid.UUID, rollover bool,
) error {
	if input.VehicleMode != "odometer" || input.DistanceInput == nil || input.DistanceUnit == nil || rollover {
		return nil
	}
	entries, err := s.repository.ListStatsInputs(
		ctx, input.UserID, input.VehicleID, time.Time{},
		time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		return err
	}
	current, ok := canonicalOdometerKm(*input.DistanceInput, *input.DistanceUnit)
	if !ok {
		return ErrChronology
	}
	previous, following := chronologyBounds(entries, input, excludeID)
	if previous != nil && current.Cmp(previous) < 0 {
		return ErrChronology
	}
	if following != nil && current.Cmp(following) > 0 {
		return ErrChronology
	}
	return nil
}

func chronologyBounds(entries []store.StatsInput, input store.EntryInput, excludeID uuid.UUID) (*big.Rat, *big.Rat) {
	var previous, following *big.Rat
	for _, entry := range entries {
		if entry.ID == excludeID || entry.DistanceInput == nil {
			continue
		}
		if input.EpochID != uuid.Nil && entry.EpochID != input.EpochID {
			continue
		}
		value, parsed := canonicalOdometerKm(*entry.DistanceInput, valueOr(entry.DistanceUnit, ""))
		if !parsed {
			continue
		}
		if entry.OccurredAt.Before(input.OccurredAt) && (previous == nil || value.Cmp(previous) > 0) {
			previous = value
		}
		if entry.OccurredAt.After(input.OccurredAt) && (following == nil || value.Cmp(following) < 0) {
			following = value
		}
	}
	return previous, following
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

// ListByTag returns a cursor page of owner-scoped fuel entries optionally filtered by tag.
func (s *Service) ListByTag(
	ctx context.Context, ownerID, vehicleID uuid.UUID, tag string, cursor *store.Cursor, limit int32,
) (Page, error) {
	return s.ListFiltered(ctx, ownerID, vehicleID, store.EntryFilter{Tag: tag}, cursor, limit)
}

// ListFiltered returns a page of owner-scoped entries matching every filter.
func (s *Service) ListFiltered(ctx context.Context, ownerID, vehicleID uuid.UUID,
	filter store.EntryFilter, cursor *store.Cursor, limit int32,
) (Page, error) {
	if limit <= 0 || limit == math.MaxInt32 {
		return Page{}, ErrInvalidInput
	}
	filter.Tag = strings.TrimSpace(filter.Tag)
	if filter.Tag != "" {
		normalized, err := NormalizeTag(filter.Tag)
		if err != nil {
			return Page{}, err
		}
		filter.Tag = normalized
	}
	var entries []store.Entry
	var err error
	if filter.Status == "" && filter.Mode == "" {
		entries, err = s.repository.ListEntriesByTag(ctx, ownerID, vehicleID, filter.Tag, cursor, limit+1)
	} else {
		repo, ok := s.repository.(interface {
			ListFilteredEntries(context.Context, uuid.UUID, uuid.UUID,
				store.EntryFilter, *store.Cursor, int32) ([]store.Entry, error)
		})
		if !ok {
			return Page{}, errors.New("repository does not support history filters")
		}
		entries, err = repo.ListFilteredEntries(ctx, ownerID, vehicleID, filter, cursor, limit+1)
	}
	if err != nil {
		return Page{}, err
	}
	var page Page
	if len(entries) > int(limit) {
		entries = entries[:limit]
		last := entries[len(entries)-1]
		page.NextCursor = &store.Cursor{OccurredAt: last.OccurredAt, ID: last.ID}
	}
	page.Entries = make([]Entry, len(entries))
	for i, entry := range entries {
		page.Entries[i] = Entry{Entry: entry}
	}
	return page, nil
}

// ListUserTags returns all tag names owned by ownerID.
func (s *Service) ListUserTags(ctx context.Context, ownerID uuid.UUID) ([]string, error) {
	tags, err := s.repository.ListUserTags(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return names, nil
}

// ListVehicleTags returns tag names attached to ownerID's entries for vehicleID.
func (s *Service) ListVehicleTags(ctx context.Context, ownerID, vehicleID uuid.UUID) ([]string, error) {
	tags, err := s.repository.ListVehicleTags(ctx, ownerID, vehicleID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return names, nil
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
	if err = s.validateChronology(ctx, parsed, entryID, input.Rollover); err != nil {
		return nil, err
	}
	updated, err := s.repository.UpdateEntryTransactional(ctx, parsed, version)
	if err != nil {
		return nil, err
	}
	result, recomputeErr := s.recomputeAffected(ctx, ownerID, vehicleID, input.VehicleMode)
	if recomputeErr != nil {
		return nil, recomputeErr
	}
	return &Entry{
		Entry:  updated,
		Impact: impact(result, s.now()),
	}, nil
}

// Delete removes an entry and returns recalculation impact metadata.
func (s *Service) Delete(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64) (*Impact, error) {
	input := Input{}
	if err := s.enforceEpoch(ctx, ownerID, vehicleID, entryID, &input); err != nil {
		return nil, err
	}
	entry, err := s.repository.DeleteEntryTransactional(ctx, ownerID, vehicleID, entryID, version)
	if err != nil {
		return nil, err
	}
	result, recomputeErr := s.recomputeAffected(ctx, ownerID, vehicleID, entry.VehicleMode)
	if recomputeErr != nil {
		return nil, recomputeErr
	}
	resultImpact := impact(result, s.now())
	return &resultImpact, nil
}

func (s *Service) enforceEpoch(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, input *Input) error {
	current, err := s.repository.GetVehicleEntryContext(ctx, ownerID, vehicleID)
	if err != nil {
		return err
	}
	entryEpoch, err := s.repository.GetEntryEpoch(ctx, ownerID, entryID)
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
