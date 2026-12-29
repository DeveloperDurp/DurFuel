package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type Registry struct {
	requests atomic.Uint64
	errors   atomic.Uint64
	seconds  atomic.Uint64
	pool     *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Registry { return &Registry{pool: pool} }

func (r *Registry) Observe(status int, duration time.Duration) {
	r.requests.Add(1)
	if status >= http.StatusInternalServerError {
		r.errors.Add(1)
	}
	r.seconds.Add(nonNegativeUint64(duration.Milliseconds()))
}

func (r *Registry) Handler(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Content-Type", "text/plain; version=0.0.4")
	var body strings.Builder
	fmt.Fprintf(&body, "fueltracker_http_requests_total %d\nfueltracker_http_errors_total %d\n"+
		"fueltracker_http_duration_milliseconds_total %d\n", r.requests.Load(), r.errors.Load(), r.seconds.Load())
	if r.pool != nil {
		stat := r.pool.Stat()
		fmt.Fprintf(&body, "fueltracker_db_pool_acquired_connections %d\nfueltracker_db_pool_idle_connections %d\n"+
			"fueltracker_db_pool_total_connections %d\n", stat.AcquiredConns(), stat.IdleConns(), stat.TotalConns())
	}
	if _, err := fmt.Fprint(writer, body.String()); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func RoutePattern(request *http.Request) string {
	if request.Pattern != "" {
		return request.Pattern
	}
	switch {
	case request.URL.Path == "/health/ready", request.URL.Path == "/":
		return request.Method + " " + request.URL.Path
	case strings.HasPrefix(request.URL.Path, "/api/v1/"):
		return "API /api/v1/*"
	default:
		return "unknown"
	}
}

func WithTraceID(ctx context.Context, request *http.Request) context.Context {
	return propagation.TraceContext{}.Extract(ctx, propagation.HeaderCarrier(request.Header))
}

func TraceIDFromContext(ctx context.Context) string {
	id := trace.SpanContextFromContext(ctx).TraceID()
	if !id.IsValid() {
		return ""
	}
	return id.String()
}

func nonNegativeUint64(value int64) uint64 {
	if value <= 0 {
		return 0
	}
	return uint64(value)
}
