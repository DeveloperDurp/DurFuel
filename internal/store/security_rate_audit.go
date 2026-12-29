package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

const consumeRateSQL = `INSERT INTO auth_rate_limit_windows
(id,subject_key,window_started_at,request_count) VALUES ($1,$2,$3,1)
ON CONFLICT (subject_key,window_started_at)
DO UPDATE SET request_count=auth_rate_limit_windows.request_count+1
RETURNING window_started_at,request_count`

// ConsumeRate atomically increments a fixed PostgreSQL quota window.
func (s *Store) ConsumeRate(
	ctx context.Context, subject string, now time.Time, config security.RateLimit,
) (security.RateWindow, error) {
	startedAt := now.UTC().Truncate(config.Window)
	var window security.RateWindow
	err := s.db.QueryRow(ctx, consumeRateSQL, uuid.New(), subject, startedAt).Scan(&window.StartedAt, &window.Count)
	if err != nil {
		return security.RateWindow{}, mapError("consume rate limit", err)
	}
	return window, nil
}

var _ security.RateStore = (*Store)(nil)
