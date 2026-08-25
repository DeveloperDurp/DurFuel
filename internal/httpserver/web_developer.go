package httpserver

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	contractapi "gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

func (h *WebHandler) tokens(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	h.noStore(writer)
	items, err := h.deps.PATs.ListPATs(request.Context(), string(principal.UserID))
	if err != nil {
		h.renderError(writer, request, "tokens", "Tokens are temporarily unavailable.", "")
		return
	}
	h.render(writer, request, "tokens", webPage{
		Title: "Personal access tokens", User: principal, SignedIn: true,
		ShowNav: true, Tokens: items,
	})
}

func (h *WebHandler) tokenCreate(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	h.noStore(writer)
	if !h.validCSRF(request) || h.deps.PAT == nil || h.deps.PATs == nil {
		h.fail(writer, request)
		return
	}
	expires := time.Time{}
	if raw := request.FormValue("expires"); raw != "" {
		parsed, parseErr := time.Parse("2006-01-02", raw)
		if parseErr != nil {
			h.renderError(writer, request, "tokens", "Choose a valid expiration date.", "")
			return
		}
		expires = parsed
	}
	issued, err := h.deps.PAT.Issue(request.Context(), security.PATIssue{
		Principal: string(principal.UserID), Name: strings.TrimSpace(request.FormValue("name")),
		ExpiresAt: expires, Scopes: tokenScopes(request.Form["scope"]),
	})
	if err != nil {
		h.renderError(writer, request, "tokens", "Choose a name and at least one valid scope.", "")
		return
	}
	secret, err := issued.Reveal()
	if err != nil {
		h.renderError(writer, request, "tokens", "The token could not be revealed.", "")
		return
	}
	h.render(writer, request, "tokens", webPage{
		Title: "Token created", User: principal, SignedIn: true,
		ShowNav: true, Secret: secret,
	})
}

func (h *WebHandler) tokenRevoke(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	h.noStore(writer)
	if !h.validCSRF(request) || h.deps.PATs == nil {
		h.fail(writer, request)
		return
	}
	if err := h.deps.PATs.RevokePATForOwner(
		request.Context(), string(principal.UserID), request.PathValue("id"), time.Now(),
	); err != nil {
		http.NotFound(writer, request)
		return
	}
	h.redirectOrFlash(writer, request, "/tokens", "Token revoked.")
}

func (h *WebHandler) sessionRevoke(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	h.noStore(writer)
	if !h.validCSRF(request) {
		h.fail(writer, request)
		return
	}
	if err := h.deps.Account.RevokeSession(request.Context(), request.PathValue("id"), principal.UserID); err != nil {
		http.NotFound(writer, request)
		return
	}
	h.redirectOrFlash(writer, request, "/sessions", "Session revoked.")
}

func tokenScopes(values []string) []security.Scope {
	result := make([]security.Scope, 0, len(values))
	for _, value := range values {
		result = append(result, security.Scope(value))
	}
	return result
}

func (h *WebHandler) noStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "no-store, private")
	writer.Header().Set("Pragma", "no-cache")
}

func (h *WebHandler) apiDocs(writer http.ResponseWriter, request *http.Request) {
	body := contractapi.ContractBytes()
	digest := sha256.Sum256(body)
	writer.Header().Set("Cache-Control", "public, max-age=300")
	writer.Header().Set("ETag", `"`+hex.EncodeToString(digest[:])+`"`)
	if request.Header.Get("If-None-Match") == `"`+hex.EncodeToString(digest[:])+`"` {
		writer.WriteHeader(http.StatusNotModified)
		return
	}
	h.render(writer, request, "api-docs", webPage{Title: "API documentation", Digest: hex.EncodeToString(digest[:])})
}

func (h *WebHandler) apiOpenAPI(writer http.ResponseWriter, _ *http.Request) {
	body := contractapi.ContractBytes()
	digest := sha256.Sum256(body)
	writer.Header().Set("Cache-Control", "public, max-age=300")
	writer.Header().Set("ETag", `"`+hex.EncodeToString(digest[:])+`"`)
	writer.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	if _, err := writer.Write(body); err != nil {
		return
	}
}
