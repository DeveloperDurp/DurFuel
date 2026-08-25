package httpserver

import (
	"crypto/subtle"
	"net/http"
)

// CookieCSRF adapts the app's double-submit CSRF cookie to HTML route seams.
type CookieCSRF struct{}

// Token returns the request's double-submit CSRF cookie value.
func (CookieCSRF) Token(request *http.Request) string { return csrfFromRequest(request) }

// Verify compares a submitted token with the request's CSRF cookie.
func (CookieCSRF) Verify(request *http.Request, token string) bool {
	cookie, err := request.Cookie(csrfCookie)
	if err != nil || token == "" {
		return false
	}
	return len(cookie.Value) == len(token) && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(token)) == 1
}
