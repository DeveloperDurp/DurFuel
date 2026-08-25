package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/telemetry"
)

type requestIDKey struct{}

type statusWriter struct {
	http.ResponseWriter
	status int
}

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
		if metrics != nil {
			metrics.Observe(recorder.status, now.Now().Sub(started))
		}
		if request.URL.Path == "/health/live" || request.URL.Path == "/metrics" {
			return
		}
		requestIDValue := requestID(request.Context())
		if requestIDValue == "" {
			requestIDValue = request.Header.Get("X-Request-ID")
		}
		logger.InfoContext(request.Context(), "http.request.completed",
			slog.String("method", request.Method),
			slog.String("route", telemetry.RoutePattern(request)),
			slog.Int("status", recorder.status),
			slog.Duration("duration", now.Now().Sub(started)),
			slog.String("request_id", requestIDValue),
			slog.String("trace_id", telemetry.TraceIDFromContext(request.Context())),
		)
	})
}

func recovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		recorder := &statusWriter{ResponseWriter: writer}
		defer func(ctx context.Context) {
			if recovered := recover(); recovered != nil {
				logger.ErrorContext(ctx, "http.panic_recovered",
					slog.String("panic_type", fmt.Sprintf("%T", recovered)),
					slog.String("request_id", requestID(ctx)),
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
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusInternalServerError)
	if _, err := writer.Write([]byte("{\"error\":\"internal_server_error\"}\n")); err != nil {
		return
	}
}

func requestID(ctx context.Context) string {
	value, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}
	return value
}

var _ http.ResponseWriter = (*statusWriter)(nil)
