package httpserver

import (
	"mime"
	"net/http"
	"strings"
)

const contentSecurityPolicy = "base-uri 'self'; default-src 'self'; form-action 'self'; " +
	"frame-ancestors 'none'; img-src 'self' data:; object-src 'none'; " +
	"script-src 'self'; style-src 'self'"

func securityBoundary(configuration Config, next http.Handler) http.Handler {
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		setSecurityHeaders(writer.Header(), configuration.Production)
		if configuration.TrustedHost != "" && !sameAuthority(request.Host, configuration.TrustedHost) {
			http.Error(writer, "bad request", http.StatusBadRequest)
			return
		}
		if isWebMutation(request) {
			if origin := request.Header.Get("Origin"); origin != "" && origin != configuration.TrustedOrigin {
				http.Error(writer, "forbidden", http.StatusForbidden)
				return
			}
			if !formContentType(request.Header.Get("Content-Type")) {
				http.Error(writer, "unsupported media type", http.StatusUnsupportedMediaType)
				return
			}
		}
		if configuration.MaxBodyBytes > 0 && request.ContentLength > configuration.MaxBodyBytes {
			http.Error(writer, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		next.ServeHTTP(writer, request)
	})
	if configuration.MaxBodyBytes > 0 {
		return http.MaxBytesHandler(handler, configuration.MaxBodyBytes)
	}
	return handler
}

func setSecurityHeaders(header http.Header, production bool) {
	header.Set("Content-Security-Policy", contentSecurityPolicy)
	header.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
	header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	if production {
		header.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
	}
}

func isWebMutation(request *http.Request) bool {
	if strings.HasPrefix(request.URL.Path, "/api/") {
		return false
	}
	return request.Method == http.MethodPost || request.Method == http.MethodPut ||
		request.Method == http.MethodPatch || request.Method == http.MethodDelete
}

func formContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		return false
	}
	return mediaType == "application/x-www-form-urlencoded" || mediaType == "multipart/form-data"
}

func sameAuthority(actual, trusted string) bool {
	return strings.EqualFold(strings.TrimSuffix(actual, "."), strings.TrimSuffix(trusted, "."))
}
