package v1

import (
	"errors"
	"net/http"
	"strings"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

// ErrInvalidBearer identifies an invalid API Authorization header or cookie attempt.
var ErrInvalidBearer = errors.New("invalid bearer authorization")

func parseBearer(request *http.Request) (string, error) {
	if len(request.Cookies()) != 0 {
		return "", ErrInvalidBearer
	}
	value := request.Header.Get("Authorization")
	parts := strings.Split(value, " ")
	if len(parts) != 2 || parts[0] != "Bearer" || parts[1] == "" || strings.ContainsAny(parts[1], " \t\r\n") {
		return "", ErrInvalidBearer
	}
	return parts[1], nil
}

// PAT authenticates the generated operation's required PAT scope.
func PAT(service security.PATService) gen.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			token, err := parseBearer(request)
			if err != nil {
				WriteProblem(writer, request, auth.ErrUnauthenticated)
				return
			}
			rawScopes, ok := request.Context().Value(gen.BearerPATScopes).([]string)
			if !ok || len(rawScopes) != 1 {
				WriteProblem(writer, request, auth.ErrUnauthenticated)
				return
			}
			record, err := service.Verify(request.Context(), token, security.Scope(rawScopes[0]))
			if err != nil {
				WriteProblem(writer, request, err)
				return
			}
			principal := auth.Principal{UserID: auth.UserID(record.Principal)}
			ctx := auth.WithPrincipal(request.Context(), principal)
			next.ServeHTTP(writer, request.WithContext(ctx))
		})
	}
}
