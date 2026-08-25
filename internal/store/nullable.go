package store

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func nullableTime(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

func timeValue(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	result := value.Time
	return &result
}

func numericValue(value *string) (pgtype.Numeric, error) {
	if value == nil {
		return pgtype.Numeric{}, nil
	}
	var result pgtype.Numeric
	if err := result.Scan(*value); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("parse decimal: %w", err)
	}
	return result, nil
}
