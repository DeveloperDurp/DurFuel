package security

import (
	"errors"
	"net/http"
)

// Stable problem metadata for idempotency conflicts.
const (
	ProblemTypeIdempotencyInFlight        = "https://fueltracker.dev/problems/idempotency-in-flight"
	ProblemTypeIdempotencyPayloadMismatch = "https://fueltracker.dev/problems/idempotency-payload-mismatch"
	ProblemCodeIdempotencyInFlight        = "idempotency_in_flight"
	ProblemCodeIdempotencyPayloadMismatch = "idempotency_payload_mismatch"
)

// Problem is transport-neutral metadata for Todo 18's RFC 9457 mapper.
type Problem struct {
	Type   string
	Code   string
	Status int
}

// ProblemError preserves domain identity while exposing stable problem metadata.
type ProblemError struct {
	cause   error
	problem Problem
}

func (e *ProblemError) Error() string { return e.cause.Error() }
func (e *ProblemError) Unwrap() error { return e.cause }

// Metadata returns the stable mapping fields for this error.
func (e *ProblemError) Metadata() Problem { return e.problem }

func newProblemError(cause error, problem Problem) *ProblemError {
	return &ProblemError{cause: cause, problem: problem}
}

// ProblemFor is the Todo 18 mapping contract; it never serializes transport data.
func ProblemFor(err error) (Problem, bool) {
	var problemErr *ProblemError
	if !errors.As(err, &problemErr) {
		return Problem{}, false
	}
	return problemErr.Metadata(), true
}

// Idempotency conflict errors are stable transport-neutral classifications.
var (
	ErrIdempotencyInFlight = newProblemError(
		errors.New("idempotency request is in flight"),
		Problem{
			Status: http.StatusConflict, Type: ProblemTypeIdempotencyInFlight,
			Code: ProblemCodeIdempotencyInFlight,
		},
	)
	ErrIdempotencyPayloadMismatch = newProblemError(
		errors.New("idempotency key payload mismatch"),
		Problem{
			Status: http.StatusUnprocessableEntity, Type: ProblemTypeIdempotencyPayloadMismatch,
			Code: ProblemCodeIdempotencyPayloadMismatch,
		},
	)
)
