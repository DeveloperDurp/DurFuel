package security

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
)

// ErrRateSubjectInvalid identifies an unbounded or malformed rate subject.
var ErrRateSubjectInvalid = errors.New("invalid rate-limit subject")

// RateLimit defines a fixed PostgreSQL-backed quota window.
type RateLimit struct {
	Limit  int
	Window time.Duration
}

// RateWindow is the current persisted counter window.
type RateWindow struct {
	StartedAt time.Time
	Count     int
}

// RateStore atomically increments a PostgreSQL rate window.
type RateStore interface {
	ConsumeRate(context.Context, string, time.Time, RateLimit) (RateWindow, error)
}

// RateResult contains the decision and HTTP RateLimit response fields.
type RateResult struct {
	Headers http.Header
	Allowed bool
}

// RateLimiter evaluates a principal or endpoint quota.
type RateLimiter struct {
	store  RateStore
	clock  clock.Clock
	config RateLimit
}

// NewRateLimiter constructs a rate limiter over a persistent store.
func NewRateLimiter(store RateStore, clock clock.Clock, config RateLimit) RateLimiter {
	return RateLimiter{store: store, clock: clock, config: config}
}

// Allow consumes one request and returns HTTP RateLimit quota headers.
func (l RateLimiter) Allow(ctx context.Context, subject string) (RateResult, error) {
	if len(subject) == 0 || len(subject) > 255 || strings.TrimSpace(subject) != subject {
		return RateResult{}, ErrRateSubjectInvalid
	}
	if l.config.Limit < 1 || l.config.Window <= 0 {
		return RateResult{}, errors.New("invalid rate limit")
	}
	if err := ctx.Err(); err != nil {
		return RateResult{}, err
	}
	now := l.clock.Now()
	window, err := l.store.ConsumeRate(ctx, subject, now, l.config)
	if err != nil {
		return RateResult{}, err
	}
	remaining := max(0, l.config.Limit-window.Count)
	remainingDuration := max(0, window.StartedAt.Add(l.config.Window).Sub(now))
	reset := int64(remainingDuration / time.Second)
	if remainingDuration%time.Second != 0 {
		reset++
	}
	headers := http.Header{}
	headers.Set("RateLimit-Limit", strconv.Itoa(l.config.Limit))
	headers.Set("RateLimit-Remaining", strconv.Itoa(remaining))
	headers.Set("RateLimit-Reset", strconv.FormatInt(reset, 10))
	return RateResult{Allowed: window.Count <= l.config.Limit, Headers: headers}, nil
}
