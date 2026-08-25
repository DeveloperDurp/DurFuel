package v1

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

// ErrInvalidBearer identifies an invalid API Authorization header or cookie attempt.
var ErrInvalidBearer = errors.New("invalid bearer authorization")

type principalKey struct{}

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

func scopeFor(scope security.Scope) (security.Scope, error) {
	switch scope {
	case security.ScopeVehiclesRead, security.ScopeVehiclesWrite,
		security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite,
		security.ScopeStatsRead, security.ScopeExportsRead:
		return scope, nil
	default:
		return "", fmt.Errorf("unsupported API scope %q", scope)
	}
}

// PrincipalFromContext returns the authenticated API principal.
func PrincipalFromContext(ctx context.Context) (auth.Principal, error) {
	principal, ok := ctx.Value(principalKey{}).(auth.Principal)
	if !ok || principal.UserID == "" {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	return principal, nil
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
			required, err := scopeFor(security.Scope(rawScopes[0]))
			if err != nil {
				WriteProblem(writer, request, auth.ErrUnauthenticated)
				return
			}
			record, err := service.Verify(request.Context(), token, required)
			if err != nil {
				WriteProblem(writer, request, err)
				return
			}
			principal := auth.Principal{UserID: auth.UserID(record.Principal)}
			ctx := context.WithValue(request.Context(), principalKey{}, principal)
			next.ServeHTTP(writer, request.WithContext(ctx))
		})
	}
}
