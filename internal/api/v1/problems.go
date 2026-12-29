package v1

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// Problem is the RFC 9457 response envelope used by the API boundary.
type Problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Code     string `json:"code,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
	Status   int    `json:"status"`
}

// MapError converts internal errors into stable public problem metadata.
func MapError(err error) Problem {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return problem("payload-too-large", "Request body too large", http.StatusRequestEntityTooLarge)
	}
	var statusErr *problemStatusError
	if errors.As(err, &statusErr) {
		return problem(statusErr.kind, statusErr.title, statusErr.status)
	}
	for _, mapper := range []func(error) (Problem, bool){
		mapOpenAPIError, mapGeneratedError, mapSecurityError, mapDomainError,
	} {
		if problem, ok := mapper(err); ok {
			return problem
		}
	}
	return problem("internal", "Internal server error", http.StatusInternalServerError)
}

func mapOpenAPIError(err error) (Problem, bool) {
	if errors.Is(err, routers.ErrPathNotFound) {
		return problem("not-found", "Not found", http.StatusNotFound), true
	}
	if errors.Is(err, routers.ErrMethodNotAllowed) {
		return problem("method-not-allowed", "Method not allowed", http.StatusMethodNotAllowed), true
	}
	var requestErr *openapi3filter.RequestError
	if errors.As(err, &requestErr) {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		if errors.As(requestErr, &syntaxErr) || errors.As(requestErr, &typeErr) {
			return problem("malformed-request", "Malformed request", http.StatusBadRequest), true
		}
		if requestErr.RequestBody != nil {
			return problem("validation", "Validation failed", http.StatusUnprocessableEntity), true
		}
		return problem("validation", "Validation failed", http.StatusBadRequest), true
	}
	var validationErr *openapi3filter.ValidationError
	if errors.As(err, &validationErr) {
		status := validationErr.StatusCode()
		if status < http.StatusBadRequest || status > 599 {
			status = http.StatusUnprocessableEntity
		}
		return problem("validation", "Validation failed", status), true
	}
	return Problem{}, false
}

func mapGeneratedError(err error) (Problem, bool) {
	var parameterErr *gen.InvalidParamFormatError
	if errors.As(err, &parameterErr) {
		return problem("validation", "Validation failed", http.StatusBadRequest), true
	}
	var requiredHeaderErr *gen.RequiredHeaderError
	if errors.As(err, &requiredHeaderErr) {
		return problem("validation", "Validation failed", http.StatusBadRequest), true
	}
	var unmarshalErr *gen.UnmarshalingParamError
	if errors.As(err, &unmarshalErr) {
		return problem("malformed-request", "Malformed request", http.StatusBadRequest), true
	}
	return Problem{}, false
}

func mapSecurityError(err error) (Problem, bool) {
	if metadata, ok := security.ProblemFor(err); ok {
		return Problem{
			Type: metadata.Type, Title: http.StatusText(metadata.Status), Status: metadata.Status,
			Code: metadata.Code, Detail: metadata.Code,
		}, true
	}
	switch {
	case errors.Is(err, auth.ErrForbidden), errors.Is(err, auth.ErrUserNotFound), errors.Is(err, store.ErrNotFound):
		return problem("not-found", "Not found", http.StatusNotFound), true
	case errors.Is(err, auth.ErrUnauthenticated), errors.Is(err, security.ErrInvalidPAT),
		errors.Is(err, security.ErrPATExpired), errors.Is(err, security.ErrPATRevoked),
		errors.Is(err, security.ErrPATScope):
		return problem("unauthorized", "Unauthorized", http.StatusUnauthorized), true
	case errors.Is(err, security.ErrETagMismatch):
		return problem("precondition-failed", "Precondition failed", http.StatusPreconditionFailed), true
	case errors.Is(err, store.ErrConflict):
		return problem("conflict", "Conflict", http.StatusConflict), true
	}
	return Problem{}, false
}

func mapDomainError(err error) (Problem, bool) {
	switch {
	case errors.Is(err, store.ErrInvalidCursor), errors.Is(err, security.ErrIdempotencyKeyInvalid),
		errors.Is(err, statistics.ErrInvalidRange):
		return problem("validation", "Validation failed", http.StatusBadRequest), true
	case errors.Is(err, vehicle.ErrNicknameRequired), errors.Is(err, domain.ErrInvalidUnit),
		errors.Is(err, domain.ErrDecimalPrecision), errors.Is(err, domain.ErrInvalidTime),
		errors.Is(err, domain.ErrEmptyValue), errors.Is(err, domain.ErrNegativeValue),
		errors.Is(err, domain.ErrInvalidCurrency), errors.Is(err, domain.ErrZeroDenominator),
		errors.Is(err, fuelentry.ErrInvalidTag), errors.Is(err, fuelentry.ErrInvalidInput),
		errors.Is(err, fuelentry.ErrZeroVolume), errors.Is(err, fuelentry.ErrMissedVolume),
		errors.Is(err, fuelentry.ErrChronology), errors.Is(err, fuelentry.ErrEpochMismatch),
		errors.Is(err, fuelentry.ErrPriceCurrencyPair):
		return problem("validation", "Validation failed", http.StatusUnprocessableEntity), true
	case errors.Is(err, fuelentry.ErrDuplicateConfirmationRequired):
		return problem("conflict", "Conflict", http.StatusConflict), true
	case errors.Is(err, context.DeadlineExceeded):
		return problem("timeout", "Gateway timeout", http.StatusGatewayTimeout), true
	case errors.Is(err, context.Canceled):
		return problem("timeout", "Request timeout", http.StatusRequestTimeout), true
	}
	return Problem{}, false
}

func problem(kind, title string, status int) Problem {
	return Problem{Type: "https://fueltracker.dev/problems/" + kind, Title: title, Status: status}
}

// WriteProblem writes one sanitized application/problem+json response.
func WriteProblem(writer http.ResponseWriter, request *http.Request, err error) {
	response := MapError(err)
	if response.Status == http.StatusUnauthorized {
		writer.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	}
	response.Instance = request.URL.Path
	writer.Header().Set("Content-Type", "application/problem+json")
	writer.WriteHeader(response.Status)
	if encodeErr := json.NewEncoder(writer).Encode(response); encodeErr != nil {
		return
	}
}

// RedactedLogger logs request metadata without credentials or request bodies.
func RedactedLogger(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		recorder := &responseRecorder{ResponseWriter: writer}
		next.ServeHTTP(recorder, request)
		logger.InfoContext(request.Context(), "api.request.completed",
			slog.String("method", request.Method), slog.String("path", request.URL.Path),
			slog.Int("status", recorder.status), slog.String("request_id", requestID(request.Context())))
	})
}

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (recorder *responseRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *responseRecorder) Write(body []byte) (int, error) {
	if recorder.status == 0 {
		recorder.WriteHeader(http.StatusOK)
	}
	return recorder.ResponseWriter.Write(body)
}

func requestID(ctx context.Context) string {
	value, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}
	return value
}
