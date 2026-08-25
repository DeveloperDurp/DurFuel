package v1

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// OpenAPIValidation validates routing, parameters, headers, and request bodies.
func OpenAPIValidation(document *openapi3.T, next http.Handler) (http.Handler, error) {
	router, err := gorillamux.NewRouter(document)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, readErr := requestBody(request)
		if readErr != nil {
			WriteProblem(writer, request, readErr)
			return
		}
		validationRequest, requestErr := contractRequest(document, request, body)
		if requestErr != nil {
			WriteProblem(writer, request, requestErr)
			return
		}
		route, params, routeErr := router.FindRoute(validationRequest)
		if routeErr != nil {
			WriteProblem(writer, request, routeErr)
			return
		}
		validationErr := openapi3filter.ValidateRequest(request.Context(), &openapi3filter.RequestValidationInput{
			Request: validationRequest, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		})
		if validationErr != nil {
			WriteProblem(writer, request, validationErr)
			return
		}
		restoreBody(request, body)
		next.ServeHTTP(writer, request)
	}), nil
}

func requestBody(request *http.Request) ([]byte, error) {
	if request.Body == http.NoBody {
		return nil, nil
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	restoreBody(request, body)
	return body, nil
}

func restoreBody(request *http.Request, body []byte) {
	if request.Body != http.NoBody {
		request.Body = io.NopCloser(bytes.NewReader(body))
	}
}

func contractRequest(document *openapi3.T, request *http.Request, body []byte) (*http.Request, error) {
	if len(document.Servers) == 0 || document.Servers[0].URL == "" {
		return request, nil
	}
	serverURL, err := url.Parse(document.Servers[0].URL)
	if err != nil {
		return nil, err
	}
	clone := request.Clone(request.Context())
	clone.URL.Scheme = serverURL.Scheme
	clone.URL.Host = serverURL.Host
	restoreBody(clone, body)
	return clone, nil
}

// JSONContentType rejects body-bearing API requests without JSON media type.
func JSONContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if bodyBearing(request) {
			contentType := strings.ToLower(strings.TrimSpace(strings.Split(request.Header.Get("Content-Type"), ";")[0]))
			if contentType != "application/json" {
				WriteProblem(writer, request, errUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(writer, request)
	})
}

func bodyBearing(request *http.Request) bool {
	return request.Body != http.NoBody && request.ContentLength != 0 &&
		request.Method != http.MethodGet && request.Method != http.MethodDelete
}

var errUnsupportedMediaType = &problemStatusError{
	kind:   "validation",
	status: http.StatusBadRequest,
	title:  "Unsupported media type",
}

type problemStatusError struct {
	kind   string
	title  string
	status int
}

func (e *problemStatusError) Error() string { return e.title }
