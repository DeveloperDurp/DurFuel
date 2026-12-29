package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/telemetry"
)

const (
	keyMethod    = "method"
	keyRoute     = "route"
	keyStatus    = "status"
	keyDuration  = "duration"
	keyRequestID = "request_id"
	keyTraceID   = "trace_id"
	keyPanicType = "panic_type"
)

type requestIDKey struct{}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (writer *statusWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *statusWriter) WriteHeader(status int) {
	if writer.status != 0 {
		return
	}
	writer.status = status
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *statusWriter) Write(body []byte) (int, error) {
	if writer.status == 0 {
		writer.WriteHeader(http.StatusOK)
	}
	return writer.ResponseWriter.Write(body)
}

func requestIDs(generator IDGenerator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID, err := generator.NewID()
		if err != nil {
			writeInternalError(writer)
			return
		}
		writer.Header().Set("X-Request-ID", requestID)
		request.Header.Set("X-Request-ID", requestID)
		requestContext := context.WithValue(request.Context(), requestIDKey{}, requestID)
		requestContext = telemetry.WithTraceID(requestContext, request)
		next.ServeHTTP(writer, request.WithContext(requestContext))
	})
}

func requestLogger(logger *slog.Logger, now clock.Clock, metrics *telemetry.Registry, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := now.Now()
		recorder := &statusWriter{ResponseWriter: writer}
		next.ServeHTTP(recorder, request)
		if recorder.status == 0 {
			recorder.status = http.StatusOK
		}
		duration := now.Now().Sub(started)
		if metrics != nil {
			metrics.Observe(recorder.status, duration)
		}
		if request.URL.Path == "/health/live" || request.URL.Path == "/metrics" {
			return
		}
		logger.InfoContext(request.Context(), "http.request.completed",
			slog.String(keyMethod, request.Method),
			slog.String(keyRoute, telemetry.RoutePattern(request)),
			slog.Int(keyStatus, recorder.status),
			slog.Duration(keyDuration, duration),
			slog.String(keyRequestID, requestID(request.Context())),
			slog.String(keyTraceID, telemetry.TraceIDFromContext(request.Context())),
		)
	})
}

func recovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		recorder := &statusWriter{ResponseWriter: writer}
		defer func(ctx context.Context) {
			if recovered := recover(); recovered != nil {
				if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(http.ErrAbortHandler)
				}
				logger.ErrorContext(ctx, "http.panic_recovered",
					slog.String(keyPanicType, fmt.Sprintf("%T", recovered)),
					slog.String(keyRequestID, requestID(ctx)),
				)
				if recorder.status == 0 {
					writeInternalError(recorder)
				}
			}
		}(request.Context())
		next.ServeHTTP(recorder, request)
	})
}

func writeInternalError(writer http.ResponseWriter) {
	writeStatus(writer, http.StatusInternalServerError, `{"error":"internal_server_error"}`)
}

func writeStatus(writer http.ResponseWriter, status int, body string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if _, err := fmt.Fprintln(writer, body); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func requestID(ctx context.Context) string {
	value, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}
	return value
}
