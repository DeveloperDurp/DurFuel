package security

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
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

// RateResult contains the decision and RFC 9331 response fields.
type RateResult struct {
	Headers http.Header
	Allowed bool
}

// RateLimiter evaluates a principal or endpoint quota.
type RateLimiter struct {
	store  RateStore
	clock  Clock
	config RateLimit
}

// NewRateLimiter constructs a rate limiter over a persistent store.
func NewRateLimiter(store RateStore, clock Clock, config RateLimit) RateLimiter {
	return RateLimiter{store: store, clock: clock, config: config}
}

// Allow consumes one request and returns RFC 9331 quota headers.
func (l RateLimiter) Allow(ctx context.Context, subject string) RateResult {
	if len(subject) == 0 || len(subject) > 255 || strings.TrimSpace(subject) != subject ||
		l.config.Limit < 1 || l.config.Window <= 0 {
		return RateResult{Headers: http.Header{}}
	}
	now := l.clock.Now()
	window, err := l.store.ConsumeRate(ctx, subject, now, l.config)
	if err != nil {
		return RateResult{Headers: http.Header{}}
	}
	remaining := l.config.Limit - window.Count
	if remaining < 0 {
		remaining = 0
	}
	remainingDuration := window.StartedAt.Add(l.config.Window).Sub(now)
	reset := int64(remainingDuration / time.Second)
	if remainingDuration%time.Second != 0 {
		reset++
	}
	if reset < 0 {
		reset = 0
	}
	headers := http.Header{}
	headers.Set("RateLimit-Limit", strconv.Itoa(l.config.Limit))
	headers.Set("RateLimit-Remaining", strconv.Itoa(remaining))
	headers.Set("RateLimit-Reset", strconv.FormatInt(reset, 10))
	return RateResult{Allowed: window.Count <= l.config.Limit, Headers: headers}
}
