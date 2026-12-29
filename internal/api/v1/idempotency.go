package v1

import (
	"net/http"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

func idempotencyMiddleware(service *security.IdempotencyService) gen.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPost {
				next.ServeHTTP(writer, request)
				return
			}
			if err := handleIdempotency(service, next, writer, request); err != nil {
				WriteProblem(writer, request, err)
			}
		})
	}
}

func handleIdempotency(
	service *security.IdempotencyService, next http.Handler, writer http.ResponseWriter, request *http.Request,
) error {
	principal, err := auth.PrincipalFromContext(request.Context())
	if err != nil {
		return err
	}
	body, err := requestBody(request)
	if err != nil {
		return err
	}
	idempotencyRequest := security.IdempotencyRequest{
		Principal: string(principal.UserID), Operation: request.Method + " " + request.URL.Path,
		Key: request.Header.Get("Idempotency-Key"), Body: body,
	}
	claim, err := service.Claim(request.Context(), idempotencyRequest)
	if err != nil {
		return err
	}
	if !claim.Owner {
		writeStoredResponse(writer, claim.Replay)
		return nil
	}
	recorder := newBufferedWriter()
	next.ServeHTTP(recorder, request)
	response := recorder.response()
	if err = service.Complete(request.Context(), idempotencyRequest, response); err != nil {
		return err
	}
	writeStoredResponse(writer, response)
	return nil
}
