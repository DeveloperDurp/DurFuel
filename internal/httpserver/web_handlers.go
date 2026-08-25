package httpserver

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

const (
	csrfCookie    = "csrf_token"
	sessionCookie = "session"
)

func (h *WebHandler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", h.home)
	mux.HandleFunc("GET /signup", h.signup)
	mux.HandleFunc("POST /signup", h.signup)
	mux.HandleFunc("GET /verify", h.verify)
	mux.HandleFunc("GET /login", h.login)
	mux.HandleFunc("POST /login", h.login)
	mux.HandleFunc("GET /forgot", h.forgot)
	mux.HandleFunc("POST /forgot", h.forgot)
	mux.HandleFunc("GET /reset", h.reset)
	mux.HandleFunc("POST /reset", h.reset)
	mux.HandleFunc("GET /dashboard", h.dashboard)
	mux.HandleFunc("GET /vehicles", h.vehicles)
	mux.HandleFunc("GET /vehicles/new", h.vehicleForm)
	mux.HandleFunc("POST /vehicles", h.vehicleCreate)
	mux.HandleFunc("GET /vehicles/{id}/edit", h.vehicleEdit)
	mux.HandleFunc("POST /vehicles/{id}", h.vehicleUpdate)
	mux.HandleFunc("POST /vehicles/{id}/retire", h.vehicleRetire)
	mux.HandleFunc("POST /vehicles/{id}/reactivate", h.vehicleReactivate)
	mux.HandleFunc("GET /sessions", h.sessions)
	mux.HandleFunc("POST /sessions/{id}/revoke", h.sessionRevoke)
	mux.HandleFunc("GET /settings/sessions", h.sessions)
	mux.HandleFunc("POST /settings/sessions/{id}/revoke", h.sessionRevoke)
	mux.HandleFunc("GET /tokens", h.tokens)
	mux.HandleFunc("POST /tokens", h.tokenCreate)
	mux.HandleFunc("POST /tokens/{id}/revoke", h.tokenRevoke)
	mux.HandleFunc("GET /settings/tokens", h.tokens)
	mux.HandleFunc("POST /settings/tokens", h.tokenCreate)
	mux.HandleFunc("POST /settings/tokens/{id}/revoke", h.tokenRevoke)
	mux.HandleFunc("GET /docs/api", h.apiDocs)
	mux.HandleFunc("GET /docs/api/openapi.yaml", h.apiOpenAPI)
	mux.HandleFunc("GET /api-docs", h.apiDocs)
	mux.HandleFunc("GET /api/openapi.yaml", h.apiOpenAPI)
	mux.HandleFunc("POST /logout", h.logout)
	if h.deps.CSV != nil || h.deps.FuelEntries != nil || h.deps.Statistics != nil {
		mux.HandleFunc("GET /vehicles/", h.vehicleSubtree)
		mux.HandleFunc("POST /vehicles/", h.vehicleSubtree)
		mux.HandleFunc("GET /imports/", h.csv)
		mux.HandleFunc("POST /imports/", h.csv)
		mux.HandleFunc("GET /imports/{id}/errors.csv", h.csv)
		mux.HandleFunc("GET /csv/", h.csv)
	}
	return h.withCSRF(mux)
}

func (h *WebHandler) csv(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	request = request.WithContext(auth.WithPrincipal(request.Context(), principal))
	h.deps.CSV.ServeHTTP(writer, request)
}

func (h *WebHandler) vehicleSubtree(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	request = request.WithContext(auth.WithPrincipal(request.Context(), principal))
	if strings.Contains(request.URL.Path, "/statistics") && h.deps.Statistics != nil {
		h.deps.Statistics.ServeHTTP(writer, request)
		return
	}
	if strings.Contains(request.URL.Path, "/fuel-entries") && h.deps.FuelEntries != nil {
		h.deps.FuelEntries.ServeHTTP(writer, request)
		return
	}
	if h.deps.CSV != nil {
		h.deps.CSV.ServeHTTP(writer, request)
		return
	}
	http.NotFound(writer, request)
}

func (h *WebHandler) home(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.principal(r); ok {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	h.render(w, r, "landing", webPage{Title: "Fueltracker"})
}

func (h *WebHandler) signup(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.render(w, r, "signup", webPage{Title: "Create account"})
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.RegisterInput{Email: strings.TrimSpace(r.FormValue("email")), Password: r.FormValue("password")}
	if input.Email == "" || len(input.Password) < 10 {
		h.renderError(w, r, "signup", "Enter an email and a password of at least 10 characters.", input.Email)
		return
	}
	_, err := h.deps.Account.Register(r.Context(), input)
	if err != nil {
		h.renderError(w, r, "signup", "We could not create that account. Check the form and try again.", input.Email)
		return
	}
	h.redirectOrFlash(w, r, "/login", "Check your email for a verification link.")
}

func (h *WebHandler) verify(w http.ResponseWriter, r *http.Request) {
	message := "Your email is verified. You can sign in now."
	if r.URL.Query().Get("token") == "" {
		message = "That verification link is missing or expired."
	} else if _, err := h.deps.Account.VerifyEmail(r.Context(), r.URL.Query().Get("token")); err != nil {
		message = "That verification link is missing or expired."
	}
	h.render(w, r, "message", webPage{Title: "Email verification", Message: message})
}

func (h *WebHandler) login(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.render(w, r, "login", webPage{Title: "Sign in"})
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.LoginInput{Email: strings.TrimSpace(r.FormValue("email")), Password: r.FormValue("password")}
	outcome, err := h.deps.Account.Login(r.Context(), input)
	if err != nil {
		h.renderError(w, r, "login", "Email or password is incorrect.", input.Email)
		return
	}
	http.SetCookie(w, auth.NewSessionCookie(outcome.Session.Secret, outcome.Session.ExpiresAt, h.deps.Production))
	h.redirectOrFlash(w, r, "/dashboard", "Welcome back.")
}

func (h *WebHandler) forgot(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.render(w, r, "forgot", webPage{Title: "Reset your password"})
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	response, err := h.deps.Account.RequestPasswordReset(r.Context(), strings.TrimSpace(r.FormValue("email")))
	if err != nil {
		h.renderError(w, r, "forgot", "Enter a valid email address and try again.", r.FormValue("email"))
		return
	}
	h.redirectOrFlash(w, r, "/forgot", response.Message)
}

func (h *WebHandler) reset(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.render(w, r, "reset", webPage{
			Title: "Choose a new password",
			Form:  map[string]string{"token": r.URL.Query().Get("token")},
		})
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.ResetPasswordInput{Token: r.FormValue("token"), Password: r.FormValue("password")}
	if len(input.Password) < 10 {
		h.renderError(w, r, "reset", "Use a password of at least 10 characters.", "")
		return
	}
	if _, err := h.deps.Account.ResetPassword(r.Context(), input); err != nil {
		h.renderError(w, r, "reset", "That reset link is missing or expired.", "")
		return
	}
	h.redirectOrFlash(w, r, "/login", "Your password was updated. Sign in with your new password.")
}

func (h *WebHandler) dashboard(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	vehicles, err := h.deps.Vehicles.ListActive(r.Context(), uuid.MustParse(string(principal.UserID)))
	if err != nil {
		h.renderError(w, r, "dashboard", "Your vehicles are temporarily unavailable.", "")
		return
	}
	h.render(w, r, "dashboard", webPage{
		Title: "Dashboard", User: principal, SignedIn: true,
		Vehicles: vehicles, ShowNav: true,
	})
}

func (h *WebHandler) vehicles(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	items, err := h.deps.Vehicles.List(r.Context(), uuid.MustParse(string(principal.UserID)))
	if err != nil {
		h.renderError(w, r, "vehicles", "Your vehicles are temporarily unavailable.", "")
		return
	}
	h.render(w, r, "vehicles", webPage{
		Title: "Vehicles", User: principal, SignedIn: true,
		Vehicles: items, ShowNav: true,
	})
}

func (h *WebHandler) vehicleForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.principal(r); !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	h.render(w, r, "vehicle-form", webPage{Title: "Add vehicle", ShowNav: true})
}

func (h *WebHandler) vehicleCreate(w http.ResponseWriter, r *http.Request) {
	h.vehicleMutation(w, r, false)
}

func (h *WebHandler) vehicleUpdate(w http.ResponseWriter, r *http.Request) {
	h.vehicleMutation(w, r, true)
}

func (h *WebHandler) vehicleMutation(w http.ResponseWriter, r *http.Request, update bool) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	owner := uuid.MustParse(string(principal.UserID))
	input, inputErr := vehicleInput(r)
	if inputErr != nil {
		h.renderError(w, r, "vehicle-form", "Enter a valid model year.", input.Nickname)
		return
	}
	if update {
		h.updateVehicle(w, r, owner, input)
		return
	}
	h.createVehicle(w, r, owner, input)
}

func (h *WebHandler) createVehicle(w http.ResponseWriter, r *http.Request, owner uuid.UUID, input vehicle.Input) {
	if _, err := h.deps.Vehicles.Create(r.Context(), owner, input); err != nil {
		h.renderError(w, r, "vehicle-form", "Check the vehicle details and try again.", input.Nickname)
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle saved.")
}

func (h *WebHandler) updateVehicle(w http.ResponseWriter, r *http.Request, owner uuid.UUID, input vehicle.Input) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err != nil {
		h.renderError(w, r, "vehicle-form", "This vehicle changed. Refresh and try again.", input.Nickname)
		return
	}
	current, err := h.deps.Vehicles.Get(r.Context(), owner, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	modeChanged := input.Mode != string(current.Mode)
	if modeChanged && r.FormValue("confirm_mode") != "yes" {
		current.Nickname = input.Nickname
		current.Make = input.Make
		current.Model = input.Model
		current.Year = input.Year
		current.Mode = vehicle.TrackingMode(input.Mode)
		h.render(w, r, "vehicle-form", webPage{
			Title: "Edit vehicle", Vehicle: current,
			ShowNav: true, ConfirmMode: true,
		})
		return
	}
	if modeChanged {
		changed, changeErr := h.deps.Vehicles.ChangeMode(r.Context(), owner, id, input.Mode, true, version)
		if changeErr != nil {
			h.renderError(w, r, "vehicle-form", "Check the vehicle details and try again.", input.Nickname)
			return
		}
		version = changed.Version
	}
	if _, err = h.deps.Vehicles.Update(r.Context(), owner, id, input, version); err != nil {
		h.renderError(w, r, "vehicle-form", "Check the vehicle details and try again.", input.Nickname)
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle saved.")
}

func (h *WebHandler) vehicleEdit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	item, err := h.deps.Vehicles.Get(r.Context(), uuid.MustParse(string(principal.UserID)), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h.render(w, r, "vehicle-form", webPage{Title: "Edit vehicle", Vehicle: item, ShowNav: true})
}

func (h *WebHandler) vehicleRetire(w http.ResponseWriter, r *http.Request) {
	h.vehicleLifecycle(w, r, true)
}

func (h *WebHandler) vehicleReactivate(w http.ResponseWriter, r *http.Request) {
	h.vehicleLifecycle(w, r, false)
}

func (h *WebHandler) vehicleLifecycle(w http.ResponseWriter, r *http.Request, retire bool) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, versionErr := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if versionErr != nil {
		h.renderError(w, r, "vehicles", "This vehicle changed. Refresh and try again.", "")
		return
	}
	if retire {
		_, err = h.deps.Vehicles.Retire(r.Context(), uuid.MustParse(string(principal.UserID)), id, version)
	} else {
		_, err = h.deps.Vehicles.Reactivate(r.Context(), uuid.MustParse(string(principal.UserID)), id, version)
	}
	if err != nil {
		h.renderError(w, r, "vehicles", "That vehicle could not be updated.", "")
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle status updated.")
}

func (h *WebHandler) sessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	items, err := h.deps.Account.Sessions(r.Context(), principal.UserID)
	if err != nil {
		h.renderError(w, r, "sessions", "Sessions are temporarily unavailable.", "")
		return
	}
	h.render(w, r, "sessions", webPage{
		Title: "Sessions", User: principal, SignedIn: true,
		Sessions: items, ShowNav: true,
	})
}

func (h *WebHandler) logout(w http.ResponseWriter, r *http.Request) {
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if logoutErr := h.deps.Account.Logout(r.Context(), cookie.Value); logoutErr != nil {
			h.noStore(w)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: h.deps.Production, SameSite: http.SameSiteLaxMode,
	})
	h.redirectOrFlash(w, r, "/login", "You are signed out.")
}

func vehicleInput(r *http.Request) (vehicle.Input, error) {
	var year *int
	if raw := strings.TrimSpace(r.FormValue("year")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return vehicle.Input{}, err
		}
		year = &value
	}
	return vehicle.Input{
		Nickname: strings.TrimSpace(r.FormValue("nickname")),
		Make:     optionalForm(r.FormValue("make")), Model: optionalForm(r.FormValue("model")), Year: year,
		FuelType: "liquid", Currency: valueOr(r.FormValue("currency"), "USD"),
		DistanceUnit: valueOr(r.FormValue("distance_unit"), "mi"),
		VolumeUnit:   valueOr(r.FormValue("volume_unit"), "gal_us"),
		EconomyUnit:  valueOr(r.FormValue("economy_unit"), "distance_per_volume"),
		Timezone:     valueOr(r.FormValue("timezone"), "UTC"), Mode: valueOr(r.FormValue("mode"), "odometer"),
	}, nil
}

func optionalForm(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func (h *WebHandler) principal(r *http.Request) (auth.Principal, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return auth.Principal{}, false
	}
	principal, err := h.deps.Account.Authenticate(r.Context(), cookie.Value)
	return principal, err == nil
}

func (h *WebHandler) withCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie(csrfCookie); err != nil {
			token := csrfToken()
			http.SetCookie(w, &http.Cookie{
				Name: csrfCookie, Value: token, Path: "/", HttpOnly: false,
				Secure: h.deps.Production, SameSite: http.SameSiteLaxMode,
			})
			r = r.Clone(r.Context())
			r.AddCookie(&http.Cookie{Name: csrfCookie, Value: token})
		}
		next.ServeHTTP(w, r)
	})
}

func (h *WebHandler) validCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(csrfCookie)
	if err != nil {
		return false
	}
	supplied := r.FormValue("csrf_token")
	if supplied == "" {
		supplied = r.Header.Get("X-CSRF-Token")
	}
	return supplied != "" && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(supplied)) == 1
}

func csrfToken() string {
	bytes := make([]byte, 24)
	if _, err := rand.Read(bytes); err != nil {
		return "invalid-csrf"
	}
	return hex.EncodeToString(bytes)
}

func (h *WebHandler) render(w http.ResponseWriter, r *http.Request, name string, page webPage) {
	page.CSRF = csrfFromRequest(r)
	if page.CSRF == "" {
		page.CSRF = csrfToken()
	}
	if message := h.takeFlash(r); page.Message == "" {
		page.Message = message
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Vary", "HX-Request")
	}
	if err := h.tmpl.ExecuteTemplate(w, name, page); err != nil {
		http.Error(w, "page unavailable", http.StatusInternalServerError)
	}
}

func (h *WebHandler) renderError(w http.ResponseWriter, r *http.Request, name, message, email string) {
	titles := map[string]string{
		"signup": "Create account", "login": "Sign in", "forgot": "Reset your password",
		"reset": "Choose a new password", "vehicle-form": "Add vehicle", "dashboard": "Dashboard",
		"vehicles": "Vehicles", "sessions": "Sessions",
	}
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.render(w, r, name, webPage{Title: titles[name], Error: message, Form: map[string]string{"email": email}})
}

func (h *WebHandler) fail(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusForbidden)
	h.render(w, r, "error", webPage{
		Title: "Request rejected", Error: "Request could not be completed. Refresh and try again.",
	})
}

func (h *WebHandler) redirectOrFlash(w http.ResponseWriter, r *http.Request, location, message string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", location)
		h.render(w, r, "flash", webPage{Message: message})
		return
	}
	h.putFlash(r, message)
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func csrfFromRequest(r *http.Request) string {
	cookie, err := r.Cookie(csrfCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (h *WebHandler) putFlash(r *http.Request, message string) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		h.mu.Lock()
		h.flash[cookie.Value] = message
		h.mu.Unlock()
	}
}

func (h *WebHandler) takeFlash(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	message := h.flash[cookie.Value]
	delete(h.flash, cookie.Value)
	return message
}
