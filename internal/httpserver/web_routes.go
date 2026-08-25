package httpserver

import (
	"context"
	"net/http"
	"strings"

	"gitlab.com/fueltracker/fueltracker/internal/telemetry"
	"gitlab.com/fueltracker/fueltracker/internal/webassets"
)

// RoutesWithAPIAndWeb mounts API and HTML subtrees before the static bundle.
func RoutesWithAPIAndWeb(apiHandler, webHandler http.Handler, readiness ...func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", liveness)
	if apiHandler != nil {
		mux.Handle("/api/v1/", apiHandler)
	}
	assets, assetsErr := webassets.Handler()
	if assetsErr != nil {
		assets = http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			http.Error(writer, "frontend unavailable", http.StatusInternalServerError)
		})
	}
	if webHandler != nil {
		mux.Handle("/", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			isOpenAPI := request.URL.Path == "/docs/api/openapi.yaml" || request.URL.Path == "/api/openapi.yaml"
			if strings.Contains(request.URL.Path, ".") && !isOpenAPI {
				assets.ServeHTTP(writer, request)
				return
			}
			webHandler.ServeHTTP(writer, request)
		}))
	}
	if webHandler == nil {
		mux.Handle("/", assets)
	}
	ready := func(http.ResponseWriter, *http.Request) {}
	if len(readiness) > 0 && readiness[0] != nil {
		ready = func(writer http.ResponseWriter, request *http.Request) {
			if err := readiness[0](request.Context()); err != nil {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusServiceUnavailable)
				if _, err := writer.Write([]byte("{\"status\":\"unavailable\"}\n")); err != nil {
					return
				}
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			if _, err := writer.Write([]byte("{\"status\":\"ready\"}\n")); err != nil {
				return
			}
		}
	}
	mux.HandleFunc("GET /health/ready", ready)
	return mux
}

func RoutesWithTelemetry(apiHandler, webHandler http.Handler, metrics *telemetry.Registry, readiness ...func(context.Context) error) http.Handler {
	routes := RoutesWithAPIAndWeb(apiHandler, webHandler, readiness...)
	if metrics == nil {
		return routes
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", http.HandlerFunc(metrics.Handler))
	mux.Handle("/", routes)
	return mux
}
