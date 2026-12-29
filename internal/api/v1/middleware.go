package v1

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

type requestIDKey struct{}

// RequestContext assigns request and trace identifiers.
func RequestContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID := request.Header.Get("X-Request-ID")
		if requestID == "" {
			bytes := make([]byte, 16)
			if _, err := rand.Read(bytes); err != nil {
				WriteProblem(writer, request, err)
				return
			}
			requestID = hex.EncodeToString(bytes)
		}
		traceID := request.Header.Get("Trace-Id")
		if traceID == "" {
			traceID = requestID
		}
		ctx := context.WithValue(request.Context(), requestIDKey{}, requestID)
		writer.Header().Set("X-Request-ID", requestID)
		writer.Header().Set("Trace-Id", traceID)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

// Recovery converts handler panics into sanitized problem responses.
func Recovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recover() != nil {
				if writer.Header().Get("Content-Type") == "" {
					WriteProblem(writer, request, errInternal)
				}
			}
		}()
		next.ServeHTTP(writer, request)
	})
}

var errInternal = errors.New("internal server error")

// Limits applies the request body and execution time bounds.
func Limits(maxBody int64, timeout time.Duration, next http.Handler) http.Handler {
	handler := next
	if maxBody > 0 {
		handler = http.MaxBytesHandler(handler, maxBody)
	}
	return Timeout(timeout, handler)
}

// Timeout buffers responses so a panic cannot commit a partial result.
// Only a positive timeout runs the handler with a separate deadline.
func Timeout(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if timeout <= 0 {
			writeStoredResponse(writer, serveBuffered(next, request).response())
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()
		done := make(chan *bufferedWriter, 1)
		go func() {
			done <- serveBuffered(next, request.WithContext(ctx))
		}()
		select {
		case buffered := <-done:
			writeStoredResponse(writer, buffered.response())
		case <-ctx.Done():
			WriteProblem(writer, request, ctx.Err())
		}
	})
}

func serveBuffered(next http.Handler, request *http.Request) (buffered *bufferedWriter) {
	defer func() {
		if recover() != nil {
			buffered = newBufferedWriter()
			WriteProblem(buffered, request, errInternal)
		}
	}()
	buffered = newBufferedWriter()
	next.ServeHTTP(buffered, request)
	return buffered
}

type bufferedWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newBufferedWriter() *bufferedWriter { return &bufferedWriter{header: http.Header{}} }

func (writer *bufferedWriter) Header() http.Header { return writer.header }

func (writer *bufferedWriter) WriteHeader(status int) {
	if writer.status == 0 {
		writer.status = status
	}
}

func (writer *bufferedWriter) Write(body []byte) (int, error) {
	writer.WriteHeader(http.StatusOK)
	return writer.body.Write(body)
}

func (writer *bufferedWriter) response() security.IdempotencyResponse {
	writer.WriteHeader(http.StatusOK)
	return security.IdempotencyResponse{Status: writer.status, Body: writer.body.Bytes(), Headers: writer.header}
}

func writeStoredResponse(writer http.ResponseWriter, response security.IdempotencyResponse) {
	for key, values := range response.Headers {
		for _, value := range values {
			writer.Header().Add(key, value)
		}
	}
	writer.WriteHeader(response.Status)
	if _, err := writer.Write(response.Body); err != nil {
		return // The response is committed. A second problem response would corrupt it.
	}
}
