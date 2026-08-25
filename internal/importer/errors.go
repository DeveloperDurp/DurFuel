// Package importer provides transactional CSV staging and confirmation.
package importer

import "errors"

var (
	// ErrExpired indicates that the staging deadline has passed.
	ErrExpired = errors.New("importer: batch expired")
	// ErrStale indicates that another confirmation changed the batch version.
	ErrStale = errors.New("importer: stale batch version")
	// ErrInvalid indicates that preview contains at least one rejected row.
	ErrInvalid = errors.New("importer: batch contains invalid rows")
	// ErrUnavailable indicates that the importer has no persistence adapter.
	ErrUnavailable = errors.New("importer: store unavailable")
	// ErrRowNumberOutOfRange identifies a row number outside int32 storage bounds.
	ErrRowNumberOutOfRange = errors.New("importer: row number out of range")
)

// RowNumberError carries the rejected source row number.
type RowNumberError struct{ Value int }

func (e *RowNumberError) Error() string {
	return "importer: row number exceeds int32 bounds"
}

func (e *RowNumberError) Is(target error) bool {
	return target == ErrRowNumberOutOfRange
}
