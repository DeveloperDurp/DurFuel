package v1

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

// Options configures the generated API transport boundary.
type Options struct {
	PAT            *security.PATService
	Idempotency    *security.IdempotencyService
	Document       *openapi3.T
	RateLimiter    *security.RateLimiter
	Logger         *slog.Logger
	MaxBodyBytes   int64
	RequestTimeout time.Duration
}

// Handler mounts the generated strict chi API with transport middleware.
func Handler(server gen.StrictServerInterface, options Options) (http.Handler, error) {
	if options.PAT == nil {
		return nil, errors.New("API PAT service is required")
	}
	strict := gen.NewStrictHandlerWithOptions(server, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  WriteProblem,
		ResponseErrorHandlerFunc: WriteProblem,
	})
	router := chi.NewRouter()
	// The generator wraps in slice order. Authenticate and charge quota before claiming or replaying.
	middlewares := make([]gen.MiddlewareFunc, 0, 3)
	if options.Idempotency != nil {
		middlewares = append(middlewares, idempotencyMiddleware(options.Idempotency))
	}
	if options.RateLimiter != nil {
		middlewares = append(middlewares, func(next http.Handler) http.Handler {
			return RateLimit(options.RateLimiter, options.Logger, next)
		})
	}
	middlewares = append(middlewares, PAT(*options.PAT))
	generated := gen.HandlerWithOptions(strict, gen.ChiServerOptions{
		BaseRouter: router, Middlewares: middlewares, ErrorHandlerFunc: WriteProblem,
	})
	handler := generated
	if options.Document != nil {
		validated, err := OpenAPIValidation(options.Document, handler)
		if err != nil {
			return nil, err
		}
		handler = validated
	}
	handler = Limits(options.MaxBodyBytes, options.RequestTimeout, JSONContentType(handler))
	if options.Logger != nil {
		handler = RedactedLogger(options.Logger, handler)
	}
	return RequestContext(Recovery(handler)), nil
}

// RateLimit applies the authenticated principal's HTTP quota.
func RateLimit(limiter *security.RateLimiter, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		principal, err := auth.PrincipalFromContext(request.Context())
		if err != nil {
			WriteProblem(writer, request, err)
			return
		}
		result, err := limiter.Allow(request.Context(), "api:"+string(principal.UserID))
		if err != nil {
			if logger != nil {
				logger.ErrorContext(request.Context(), "api.rate_limit.unavailable")
			}
			WriteProblem(writer, request, &problemStatusError{
				status: http.StatusServiceUnavailable, title: "Service unavailable", kind: "rate-limit-unavailable",
			})
			return
		}
		for key, values := range result.Headers {
			for _, value := range values {
				writer.Header().Add(key, value)
			}
		}
		if !result.Allowed {
			WriteProblem(writer, request, errRateLimited)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

var errRateLimited = &problemStatusError{
	kind: "rate-limit", status: http.StatusTooManyRequests, title: "Too many requests",
}
