package store

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrNotFound indicates that an owner-scoped resource is absent.
	ErrNotFound = errors.New("store: not found")
	// ErrConflict indicates a uniqueness or optimistic-concurrency conflict.
	ErrConflict = errors.New("store: conflict")
	// ErrInvalidCursor indicates malformed pagination input.
	ErrInvalidCursor = errors.New("store: invalid cursor")
)

func mapError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, ErrNotFound)
	}
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" {
		return fmt.Errorf("%s: %w", operation, ErrConflict)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
