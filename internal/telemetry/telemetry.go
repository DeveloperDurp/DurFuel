package telemetry

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type traceIDKey struct{}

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
	writer.WriteHeader(http.StatusOK)
	stat := r.pool.Stat()
	writeMetric(writer, "fueltracker_http_requests_total", r.requests.Load())
	writeMetric(writer, "fueltracker_http_errors_total", r.errors.Load())
	writeMetric(writer, "fueltracker_http_duration_milliseconds_total", r.seconds.Load())
	writeMetric(writer, "fueltracker_db_pool_acquired_connections", nonNegativeUint64(int64(stat.AcquiredConns())))
	writeMetric(writer, "fueltracker_db_pool_idle_connections", nonNegativeUint64(int64(stat.IdleConns())))
	writeMetric(writer, "fueltracker_db_pool_total_connections", nonNegativeUint64(int64(stat.TotalConns())))
}

func RoutePattern(request *http.Request) string {
	if request.Pattern != "" {
		return request.Pattern
	}
	switch {
	case request.URL.Path == "/health/live":
		return "GET /health/live"
	case request.URL.Path == "/health/ready":
		return "GET /health/ready"
	case request.URL.Path == "/metrics":
		return "GET /metrics"
	case strings.HasPrefix(request.URL.Path, "/api/v1/"):
		return "API /api/v1/*"
	case request.URL.Path == "/":
		return "GET /"
	default:
		return "unknown"
	}
}

func TraceID(request *http.Request) string {
	parts := strings.Split(request.Header.Get("traceparent"), "-")
	if len(parts) != 4 || len(parts[0]) != 2 || len(parts[1]) != 32 || len(parts[2]) != 16 || len(parts[3]) != 2 {
		return ""
	}
	if _, err := hex.DecodeString(strings.Join(parts, "")); err != nil {
		return ""
	}
	if parts[1] == "00000000000000000000000000000000" {
		return ""
	}
	return parts[1]
}

func WithTraceID(ctx context.Context, request *http.Request) context.Context {
	traceID := TraceID(request)
	if traceID == "" {
		return ctx
	}
	return context.WithValue(ctx, traceIDKey{}, traceID)
}

func TraceIDFromContext(ctx context.Context) string {
	traceID, _ := ctx.Value(traceIDKey{}).(string)
	return traceID
}

func writeMetric(writer io.Writer, name string, value uint64) {
	if _, err := fmt.Fprintf(writer, "%s %s\n", name, strconv.FormatUint(value, 10)); err != nil {
		return
	}
}

func nonNegativeUint64(value int64) uint64 {
	if value <= 0 {
		return 0
	}
	return uint64(value)
}
