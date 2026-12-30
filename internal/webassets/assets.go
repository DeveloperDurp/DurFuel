// Package webassets exposes the immutable frontend bundle to the HTTP boundary.
package webassets

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
)

//go:embed dist/*
var files embed.FS

// Handler serves the generated bundle and absorbs browser favicon probes.
func Handler() http.Handler {
	assets, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	// The shell uses stable URLs while the showcase references hashed files directly.
	body, err := fs.ReadFile(assets, "manifest.json")
	if err != nil {
		panic(err)
	}
	var manifest map[string]struct{ File string }
	if err = json.Unmarshal(body, &manifest); err != nil {
		panic(err)
	}
	aliases := map[string]string{"/": manifest["index"].File}
	for name, entry := range manifest {
		aliases["/"+name+path.Ext(entry.File)] = entry.File
	}
	static := http.FileServerFS(assets)
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/favicon.ico" {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		if file := aliases[request.URL.Path]; file != "" {
			http.ServeFileFS(writer, request, assets, file)
			return
		}
		static.ServeHTTP(writer, request)
	})
}
