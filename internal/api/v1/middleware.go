package v1

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"
)

type (
	requestIDKey struct{}
	traceIDKey   struct{}
)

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
		ctx = context.WithValue(ctx, traceIDKey{}, traceID)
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

var errInternal = &internalError{}

type internalError struct{}

func (*internalError) Error() string { return "internal server error" }

// Limits applies the request body and execution time bounds.
func Limits(maxBody int64, timeout time.Duration, next http.Handler) http.Handler {
	handler := next
	if maxBody > 0 {
		handler = http.MaxBytesHandler(handler, maxBody)
	}
	return Timeout(timeout, handler)
}

// Timeout buffers a request and emits an RFC 9457 timeout problem.
func Timeout(timeout time.Duration, next http.Handler) http.Handler {
	if timeout <= 0 {
		return next
	}
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()
		buffered := newTimeoutWriter()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() {
				if recover() != nil {
					WriteProblem(buffered, request, errInternal)
				}
			}()
			next.ServeHTTP(buffered, request.WithContext(ctx))
		}()
		select {
		case <-done:
			buffered.commit(writer)
		case <-ctx.Done():
			WriteProblem(writer, request, ctx.Err())
		}
	})
}

type timeoutWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newTimeoutWriter() *timeoutWriter { return &timeoutWriter{header: http.Header{}} }

func (writer *timeoutWriter) Header() http.Header { return writer.header }

func (writer *timeoutWriter) WriteHeader(status int) {
	if writer.status == 0 {
		writer.status = status
	}
}

func (writer *timeoutWriter) Write(body []byte) (int, error) {
	if writer.status == 0 {
		writer.status = http.StatusOK
	}
	return writer.body.Write(body)
}

func (writer *timeoutWriter) commit(target http.ResponseWriter) {
	for key, values := range writer.header {
		for _, value := range values {
			target.Header().Add(key, value)
		}
	}
	if writer.status != 0 {
		target.WriteHeader(writer.status)
	}
	if _, err := target.Write(writer.body.Bytes()); err != nil {
		return
	}
}
