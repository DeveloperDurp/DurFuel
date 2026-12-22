package store

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

const checkEntryTagOwnershipSQL = `
SELECT EXISTS (
    SELECT 1
    FROM fuel_entries AS fe
    JOIN tags AS t ON t.id = $3 AND t.user_id = $1
    WHERE fe.id = $2 AND fe.user_id = $1
)`

// UpsertTag creates or returns an owner-scoped tag matched case-insensitively.
func (s *Store) UpsertTag(ctx context.Context, ownerID uuid.UUID, name string) (Tag, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Tag{}, errors.New("upsert tag: empty name")
	}
	row, err := s.q.UpsertTag(ctx, gen.UpsertTagParams{
		ID: uuid.New(), UserID: ownerID, Name: trimmed,
	})
	if err != nil {
		return Tag{}, mapError("upsert tag", err)
	}
	return tagFromRow(row), nil
}

// ListUserTags returns all tags owned by ownerID sorted case-insensitively.
func (s *Store) ListUserTags(ctx context.Context, ownerID uuid.UUID) ([]Tag, error) {
	rows, err := s.q.ListUserTags(ctx, ownerID)
	if err != nil {
		return nil, mapError("list user tags", err)
	}
	return tagsFromRows(rows), nil
}

// ListVehicleTags returns tags attached to ownerID's entries on vehicleID.
func (s *Store) ListVehicleTags(ctx context.Context, ownerID, vehicleID uuid.UUID) ([]Tag, error) {
	rows, err := s.q.ListVehicleTags(ctx, gen.ListVehicleTagsParams{
		UserID: ownerID, VehicleID: vehicleID,
	})
	if err != nil {
		return nil, mapError("list vehicle tags", err)
	}
	return tagsFromRows(rows), nil
}

// AttachEntryTag attaches an owner-scoped tag to an owner-scoped fuel entry.
func (s *Store) AttachEntryTag(ctx context.Context, ownerID, entryID, tagID uuid.UUID) error {
	rows, err := s.q.AttachEntryTag(ctx, gen.AttachEntryTagParams{
		UserID: ownerID, ID: entryID, ID_2: tagID,
	})
	if err != nil {
		return mapError("attach entry tag", err)
	}
	if rows > 0 {
		return nil
	}
	var owned bool
	checkErr := s.db.QueryRow(ctx, checkEntryTagOwnershipSQL, ownerID, entryID, tagID).Scan(&owned)
	if checkErr != nil {
		return mapError("check entry tag ownership", checkErr)
	}
	if !owned {
		return ErrNotFound
	}
	return nil
}

// DetachEntryTags removes all tag links from an owner-scoped fuel entry.
func (s *Store) DetachEntryTags(ctx context.Context, ownerID, entryID uuid.UUID) error {
	_, err := s.q.DetachEntryTags(ctx, gen.DetachEntryTagsParams{
		UserID: ownerID, ID: entryID,
	})
	if err != nil {
		return mapError("detach entry tags", err)
	}
	return nil
}

// ReplaceEntryTags atomically replaces all tags attached to an owner-scoped entry.
func (s *Store) ReplaceEntryTags(ctx context.Context, ownerID, entryID uuid.UUID, names []string) ([]string, error) {
	var attached []string
	err := s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		if detachErr := tx.DetachEntryTags(txCtx, ownerID, entryID); detachErr != nil {
			return detachErr
		}
		if len(names) == 0 {
			return nil
		}
		seen := make(map[string]struct{}, len(names))
		result := make([]string, 0, len(names))
		for _, raw := range names {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			tag, upsertErr := tx.UpsertTag(txCtx, ownerID, trimmed)
			if upsertErr != nil {
				return upsertErr
			}
			if attachErr := tx.AttachEntryTag(txCtx, ownerID, entryID, tag.ID); attachErr != nil {
				return attachErr
			}
			result = append(result, tag.Name)
		}
		sort.Slice(result, func(left, right int) bool {
			return strings.ToLower(result[left]) < strings.ToLower(result[right])
		})
		attached = result
		return nil
	})
	return attached, err
}

func (s *Store) runInTx(ctx context.Context, fn func(context.Context, *Store) error) error {
	if _, inTx := s.db.(pgx.Tx); inTx || s.pool == nil {
		return fn(ctx, s)
	}
	return s.InTransaction(ctx, fn)
}

func tagFromRow(row gen.Tag) Tag {
	return Tag{
		ID: row.ID, UserID: row.UserID, Name: row.Name,
		CreatedAt: row.CreatedAt, RowVersion: row.RowVersion,
	}
}

func tagsFromRows(rows []gen.Tag) []Tag {
	tags := make([]Tag, 0, len(rows))
	for _, row := range rows {
		tags = append(tags, tagFromRow(row))
	}
	return tags
}
