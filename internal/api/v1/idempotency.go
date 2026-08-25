package v1

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

func idempotencyMiddleware(service *security.IdempotencyService) gen.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPost || request.Header.Get("Idempotency-Key") == "" {
				next.ServeHTTP(writer, request)
				return
			}
			handled, err := handleIdempotency(service, next, writer, request)
			if err != nil {
				WriteProblem(writer, request, err)
				return
			}
			if !handled {
				next.ServeHTTP(writer, request)
			}
		})
	}
}

func handleIdempotency(
	service *security.IdempotencyService, next http.Handler, writer http.ResponseWriter, request *http.Request,
) (bool, error) {
	principal, err := PrincipalFromContext(request.Context())
	if err != nil {
		return true, err
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return true, err
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	idempotencyRequest := security.IdempotencyRequest{
		Principal: string(principal.UserID), Operation: request.Method + " " + request.URL.Path,
		Key: request.Header.Get("Idempotency-Key"), Body: body,
	}
	claim, err := service.Claim(request.Context(), idempotencyRequest)
	if err != nil {
		if errors.Is(err, security.ErrIdempotencyPayloadMismatch) ||
			errors.Is(err, security.ErrIdempotencyInFlight) {
			return true, err
		}
		return false, nil
	}
	if !claim.Owner {
		return true, writeStoredResponse(writer, claim.Replay)
	}
	recorder := newIdempotencyRecorder()
	next.ServeHTTP(recorder, request)
	response := security.IdempotencyResponse{
		Status: recorder.statusCode(), Body: recorder.body.Bytes(), Headers: recorder.header.Clone(),
	}
	completeErr := service.Complete(request.Context(), idempotencyRequest, response)
	if completeErr != nil {
		return true, completeErr
	}
	return true, recorder.commit(writer)
}

type idempotencyRecorder struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newIdempotencyRecorder() *idempotencyRecorder {
	return &idempotencyRecorder{header: make(http.Header)}
}

func (recorder *idempotencyRecorder) Header() http.Header { return recorder.header }

func (recorder *idempotencyRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
}

func (recorder *idempotencyRecorder) Write(body []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.body.Write(body)
}

func (recorder *idempotencyRecorder) statusCode() int {
	if recorder.status == 0 {
		return http.StatusOK
	}
	return recorder.status
}

func (recorder *idempotencyRecorder) commit(writer http.ResponseWriter) error {
	for key, values := range recorder.header {
		for _, value := range values {
			writer.Header().Add(key, value)
		}
	}
	writer.WriteHeader(recorder.statusCode())
	_, err := writer.Write(recorder.body.Bytes())
	return err
}

func writeStoredResponse(writer http.ResponseWriter, response security.IdempotencyResponse) error {
	for key, values := range response.Headers {
		for _, value := range values {
			writer.Header().Add(key, value)
		}
	}
	writer.WriteHeader(response.Status)
	_, err := writer.Write(response.Body)
	return err
}
