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
	if webHandler == nil {
		mux.Handle("/", assets)
	} else {
		for _, path := range []string{"/app.js", "/theme.js", "/styles.css", "/favicon.ico"} {
			mux.Handle("GET "+path, assets)
		}
		mux.HandleFunc("GET /assets/{font}", func(w http.ResponseWriter, r *http.Request) {
			font := r.PathValue("font")
			if strings.Contains(font, "/") || !strings.HasSuffix(font, ".woff2") {
				http.NotFound(w, r)
				return
			}
			assets.ServeHTTP(w, r)
		})
		mux.Handle("/", webHandler)
	}
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		for _, probe := range readiness {
			if probe != nil && probe(r.Context()) != nil {
				writeStatus(w, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
				return
			}
		}
		writeStatus(w, http.StatusOK, `{"status":"ready"}`)
	})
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
