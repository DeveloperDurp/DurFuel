// Package webassets exposes the immutable frontend bundle to the HTTP boundary.
package webassets

import (
	"embed"
	"io/fs"
	"net/http"
)

// Files contains the generated frontend bundle.
//
//go:embed dist/*
var Files embed.FS

// FS returns the generated bundle filesystem.
func FS() (fs.FS, error) {
	return fs.Sub(Files, "dist")
}

// Handler serves the generated bundle and absorbs browser favicon probes.
func Handler() (http.Handler, error) {
	assets, err := FS()
	if err != nil {
		return nil, err
	}
	static := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/favicon.ico" {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		static.ServeHTTP(writer, request)
	}), nil
}
