package httpserver

import (
	"cmp"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

const (
	csrfCookie    = "csrf_token"
	sessionCookie = "session"
)

func (h *webHandler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.home)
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
	mux.HandleFunc("GET /api-docs", h.apiDocs)
	mux.HandleFunc("POST /logout", h.logout)
	if h.deps.CSV != nil || h.deps.FuelEntries != nil || h.deps.Statistics != nil {
		mux.HandleFunc("GET /vehicles/", h.vehicleSubtree)
		mux.HandleFunc("POST /vehicles/", h.vehicleSubtree)
	}
	if h.deps.CSV != nil {
		mux.HandleFunc("GET /imports/", h.csv)
		mux.HandleFunc("POST /imports/", h.csv)
		mux.HandleFunc("GET /csv/", h.csv)
	}
	public := http.NewServeMux()
	public.HandleFunc("GET /docs/api/openapi.yaml", h.apiOpenAPI)
	public.HandleFunc("GET /api/openapi.yaml", h.apiOpenAPI)
	public.Handle("/", h.withCSRF(mux))
	return public
}

func (h *webHandler) csv(writer http.ResponseWriter, request *http.Request) {
	principal, ok := h.principal(request)
	if !ok {
		http.Redirect(writer, request, "/login", http.StatusSeeOther)
		return
	}
	request = request.WithContext(auth.WithPrincipal(request.Context(), principal))
	h.deps.CSV.ServeHTTP(writer, request)
}

func (h *webHandler) vehicleSubtree(writer http.ResponseWriter, request *http.Request) {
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

func (h *webHandler) home(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.principal(r); ok {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	h.renderView(w, r, http.StatusOK, ui.LandingPage(csrfFromRequest(r)))
}

func (h *webHandler) signup(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.renderView(w, r, http.StatusOK, ui.SignupPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Message: h.takeFlash(w, r),
		}))
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.RegisterInput{Email: strings.TrimSpace(r.FormValue("email")), Password: r.FormValue("password")}
	if input.Email == "" || len(input.Password) < 10 {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.SignupPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Email: input.Email,
			Error: "Enter an email and a password of at least 10 characters.",
		}))
		return
	}
	_, err := h.deps.Account.Register(r.Context(), input)
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.SignupPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Email: input.Email,
			Error: "We could not create that account. Check the form and try again.",
		}))
		return
	}
	h.redirectOrFlash(w, r, "/login", "Check your email for a verification link.")
}

func (h *webHandler) verify(w http.ResponseWriter, r *http.Request) {
	message := "Your email is verified. You can sign in now."
	if r.URL.Query().Get("token") == "" {
		message = "That verification link is missing or expired."
	} else if _, err := h.deps.Account.VerifyEmail(r.Context(), r.URL.Query().Get("token")); err != nil {
		message = "That verification link is missing or expired."
	}
	h.renderView(w, r, http.StatusOK, ui.MessagePage(ui.MessagePageProps{
		Title: "Email verification", CSRF: csrfFromRequest(r), Message: message,
	}))
}

func (h *webHandler) login(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.renderView(w, r, http.StatusOK, ui.LoginPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Message: h.takeFlash(w, r),
		}))
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.LoginInput{Email: strings.TrimSpace(r.FormValue("email")), Password: r.FormValue("password")}
	outcome, err := h.deps.Account.Login(r.Context(), input)
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.LoginPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Email: input.Email, Error: "Email or password is incorrect.",
		}))
		return
	}
	http.SetCookie(w, auth.NewSessionCookie(outcome.Session.Secret, outcome.Session.ExpiresAt, h.deps.Production))
	h.redirectOrFlash(w, r, "/dashboard", "Welcome back.")
}

func (h *webHandler) forgot(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		h.renderView(w, r, http.StatusOK, ui.ForgotPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Message: h.takeFlash(w, r),
		}))
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	response, err := h.deps.Account.RequestPasswordReset(r.Context(), strings.TrimSpace(r.FormValue("email")))
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.ForgotPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Email: r.FormValue("email"),
			Error: "Enter a valid email address and try again.",
		}))
		return
	}
	h.redirectOrFlash(w, r, "/forgot", response.Message)
}

func (h *webHandler) reset(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	if r.Method == http.MethodGet {
		h.renderView(w, r, http.StatusOK, ui.ResetPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Token: r.URL.Query().Get("token"), Message: h.takeFlash(w, r),
		}))
		return
	}
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	input := account.ResetPasswordInput{Token: r.FormValue("token"), Password: r.FormValue("password")}
	if len(input.Password) < 10 {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.ResetPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Token: input.Token,
			Error: "Use a password of at least 10 characters.",
		}))
		return
	}
	if _, err := h.deps.Account.ResetPassword(r.Context(), input); err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.ResetPage(ui.AuthPageProps{
			CSRF: csrfFromRequest(r), Token: input.Token,
			Error: "That reset link is missing or expired.",
		}))
		return
	}
	h.redirectOrFlash(w, r, "/login", "Your password was updated. Sign in with your new password.")
}

func (h *webHandler) dashboard(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	ownerID := uuid.MustParse(string(principal.UserID))
	vehicles, err := h.deps.Vehicles.ListActive(r.Context(), ownerID)
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.DashboardPage(ui.DashboardPageProps{
			CSRF: csrfFromRequest(r), Error: "Your vehicles are temporarily unavailable.",
		}))
		return
	}
	var (
		summary            statistics.DashboardSummary
		summaryError       string
		summaryUnavailable bool
	)
	if h.deps.Dashboard != nil && len(vehicles) > 0 {
		loaded, sumErr := h.deps.Dashboard.DashboardSummary(r.Context(), ownerID, vehicles)
		if sumErr != nil {
			summaryError = "Fuel metrics are temporarily unavailable."
			summaryUnavailable = true
		} else {
			summary = loaded
		}
	}
	h.renderView(w, r, http.StatusOK, ui.DashboardPage(ui.DashboardPageProps{
		CSRF:               csrfFromRequest(r),
		Message:            h.takeFlash(w, r),
		Error:              summaryError,
		Vehicles:           vehicles,
		Summary:            summary,
		SummaryUnavailable: summaryUnavailable,
	}))
}

func (h *webHandler) vehicles(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	items, err := h.deps.Vehicles.List(r.Context(), uuid.MustParse(string(principal.UserID)))
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.VehiclesPage(ui.VehiclesPageProps{
			CSRF: csrfFromRequest(r), Error: "Your vehicles are temporarily unavailable.",
		}))
		return
	}
	h.renderView(w, r, http.StatusOK, ui.VehiclesPage(ui.VehiclesPageProps{
		CSRF: csrfFromRequest(r), Message: h.takeFlash(w, r), Vehicles: items,
	}))
}

func (h *webHandler) vehicleForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.principal(r); !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	h.renderView(w, r, http.StatusOK, ui.VehicleFormPage(ui.VehicleFormPageProps{
		Title: "Add vehicle", CSRF: csrfFromRequest(r),
	}))
}

func (h *webHandler) vehicleCreate(w http.ResponseWriter, r *http.Request) {
	h.vehicleMutation(w, r, false)
}

func (h *webHandler) vehicleUpdate(w http.ResponseWriter, r *http.Request) {
	h.vehicleMutation(w, r, true)
}

func (h *webHandler) vehicleMutation(w http.ResponseWriter, r *http.Request, update bool) {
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
	if update {
		h.updateVehicle(w, r, owner, input, inputErr)
		return
	}
	if inputErr != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Add vehicle", CSRF: csrfFromRequest(r),
			Vehicle: vehicleFromInput(uuid.Nil, 0, input), Error: "Enter a valid model year.",
		}))
		return
	}
	h.createVehicle(w, r, owner, input)
}

func (h *webHandler) createVehicle(w http.ResponseWriter, r *http.Request, owner uuid.UUID, input vehicle.Input) {
	if _, err := h.deps.Vehicles.Create(r.Context(), owner, input); err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Add vehicle", CSRF: csrfFromRequest(r),
			Vehicle: vehicleFromInput(uuid.Nil, 0, input),
			Error:   "Check the vehicle details and try again.",
		}))
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle saved.")
}

func (h *webHandler) updateVehicle(
	w http.ResponseWriter, r *http.Request, owner uuid.UUID, input vehicle.Input, inputErr error,
) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Edit vehicle", CSRF: csrfFromRequest(r), IsEdit: true,
			Vehicle: vehicleFromInput(id, 0, input),
			Error:   "This vehicle changed. Refresh and try again.",
		}))
		return
	}
	current, err := h.deps.Vehicles.Get(r.Context(), owner, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	submitted := vehicleFromInput(id, version, input)
	if current.Version != version {
		h.renderView(w, r, http.StatusPreconditionFailed, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Edit vehicle", CSRF: csrfFromRequest(r), IsEdit: true,
			Vehicle: submitted,
			Error:   "This vehicle changed. Refresh and try again.",
		}))
		return
	}
	if inputErr != nil || vehicle.ValidateInput(input, time.Now()) != nil {
		message := "Check the vehicle details and try again."
		if inputErr != nil {
			message = "Enter a valid model year."
		}
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Edit vehicle", CSRF: csrfFromRequest(r), IsEdit: true,
			Vehicle: submitted,
			Error:   message,
		}))
		return
	}
	confirmMode := r.FormValue("confirm_mode") == "yes"
	modeChanged := input.Mode != string(current.Mode)
	if modeChanged && !confirmMode {
		h.renderView(w, r, http.StatusOK, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Edit vehicle", CSRF: csrfFromRequest(r),
			Vehicle: submitted, IsEdit: true, ConfirmMode: true,
		}))
		return
	}
	if _, err = h.deps.Vehicles.UpdateWithMode(r.Context(), owner, id, input, confirmMode, version); err != nil {
		status, message := vehicleUpdateError(err)
		h.renderView(w, r, status, ui.VehicleFormPage(ui.VehicleFormPageProps{
			Title: "Edit vehicle", CSRF: csrfFromRequest(r), IsEdit: true,
			Vehicle: submitted, Error: message,
		}))
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle saved.")
}

func vehicleUpdateError(err error) (int, string) {
	if errors.Is(err, store.ErrConflict) {
		return http.StatusPreconditionFailed, "This vehicle changed. Refresh and try again."
	}
	return http.StatusUnprocessableEntity, "Check the vehicle details and try again."
}

func (h *webHandler) vehicleEdit(w http.ResponseWriter, r *http.Request) {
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
	h.renderView(w, r, http.StatusOK, ui.VehicleFormPage(ui.VehicleFormPageProps{
		Title: "Edit vehicle", CSRF: csrfFromRequest(r), Vehicle: item, IsEdit: true,
	}))
}

func (h *webHandler) vehicleRetire(w http.ResponseWriter, r *http.Request) {
	h.vehicleLifecycle(w, r, true)
}

func (h *webHandler) vehicleReactivate(w http.ResponseWriter, r *http.Request) {
	h.vehicleLifecycle(w, r, false)
}

func (h *webHandler) vehicleLifecycle(w http.ResponseWriter, r *http.Request, retire bool) {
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
	owner := uuid.MustParse(string(principal.UserID))
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err == nil {
		if retire {
			_, err = h.deps.Vehicles.Retire(r.Context(), owner, id, version)
		} else {
			_, err = h.deps.Vehicles.Reactivate(r.Context(), owner, id, version)
		}
	}
	if err != nil {
		status, message := vehicleUpdateError(err)
		items, listErr := h.deps.Vehicles.List(r.Context(), owner)
		if listErr != nil {
			http.Error(w, "Vehicles unavailable", http.StatusInternalServerError)
			return
		}
		h.renderView(w, r, status, ui.VehiclesPage(ui.VehiclesPageProps{
			CSRF: csrfFromRequest(r), Vehicles: items, Error: message,
		}))
		return
	}
	h.redirectOrFlash(w, r, "/vehicles", "Vehicle status updated.")
}

func (h *webHandler) sessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	h.noStore(w)
	items, err := h.deps.Account.Sessions(r.Context(), principal.UserID)
	if err != nil {
		h.renderView(w, r, http.StatusUnprocessableEntity, ui.SessionsPage(ui.SessionsPageProps{
			CSRF: csrfFromRequest(r), Error: "Sessions are temporarily unavailable.",
		}))
		return
	}
	h.renderView(w, r, http.StatusOK, ui.SessionsPage(ui.SessionsPageProps{
		CSRF: csrfFromRequest(r), Message: h.takeFlash(w, r), Sessions: items,
	}))
}

func (h *webHandler) logout(w http.ResponseWriter, r *http.Request) {
	if !h.validCSRF(r) {
		h.fail(w, r)
		return
	}
	h.noStore(w)
	h.setPrivateCookie(w, sessionCookie, "", -1)
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		err = h.deps.Account.Logout(r.Context(), cookie.Value)
		if err != nil && !errors.Is(err, auth.ErrSessionUnavailable) {
			http.Error(w, "Unable to sign out. Try again.", http.StatusInternalServerError)
			return
		}
	}
	h.redirectOrFlash(w, r, "/login", "You are signed out.")
}

func vehicleInput(r *http.Request) (vehicle.Input, error) {
	input := vehicle.Input{
		Nickname: strings.TrimSpace(r.FormValue("nickname")),
		Make:     optionalForm(r.FormValue("make")), Model: optionalForm(r.FormValue("model")),
		FuelType: "liquid", Currency: cmp.Or(r.FormValue("currency"), "USD"),
		DistanceUnit: cmp.Or(r.FormValue("distance_unit"), "mi"),
		VolumeUnit:   cmp.Or(r.FormValue("volume_unit"), "gal_us"),
		EconomyUnit:  cmp.Or(r.FormValue("economy_unit"), "distance_per_volume"),
		Timezone:     cmp.Or(r.FormValue("timezone"), "UTC"), Mode: cmp.Or(r.FormValue("mode"), "odometer"),
	}
	if raw := strings.TrimSpace(r.FormValue("year")); raw != "" {
		year, err := strconv.Atoi(raw)
		if err != nil {
			return input, err
		}
		input.Year = &year
	}
	return input, nil
}

func vehicleFromInput(id uuid.UUID, version int64, input vehicle.Input) vehicle.Vehicle {
	return vehicle.Vehicle{
		ID: id, Nickname: input.Nickname, Make: input.Make, Model: input.Model, Year: input.Year,
		Currency: vehicle.Currency(input.Currency), DistanceUnit: vehicle.DistanceUnit(input.DistanceUnit),
		VolumeUnit: vehicle.VolumeUnit(input.VolumeUnit), EconomyUnit: vehicle.EconomyUnit(input.EconomyUnit),
		Timezone: input.Timezone, Mode: vehicle.TrackingMode(input.Mode), Version: version,
	}
}

func optionalForm(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func (h *webHandler) principal(r *http.Request) (auth.Principal, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return auth.Principal{}, false
	}
	principal, err := h.deps.Account.Authenticate(r.Context(), cookie.Value)
	return principal, err == nil
}

func (h *webHandler) withCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if csrfFromRequest(r) == "" {
			token := rand.Text()
			http.SetCookie(w, &http.Cookie{
				Name: csrfCookie, Value: token, Path: "/", HttpOnly: false,
				Secure: h.deps.Production, SameSite: http.SameSiteLaxMode,
			})
			r = r.Clone(r.Context())
			cookies := r.Cookies()
			r.Header.Del("Cookie")
			r.AddCookie(&http.Cookie{Name: csrfCookie, Value: token})
			for _, cookie := range cookies {
				if cookie.Name != csrfCookie {
					r.AddCookie(cookie)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (h *webHandler) validCSRF(r *http.Request) bool {
	return (CookieCSRF{}).Verify(r, cmp.Or(r.PostFormValue(csrfCookie), r.Header.Get("X-CSRF-Token")))
}

func (h *webHandler) renderView(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	if err := ui.Render(w, r, status, component); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (h *webHandler) fail(w http.ResponseWriter, r *http.Request) {
	h.renderView(w, r, http.StatusForbidden, ui.ErrorPage(ui.ErrorPageProps{
		Title: "Request rejected",
		CSRF:  csrfFromRequest(r),
		Error: "Request could not be completed. Refresh and try again.",
	}))
}

func (h *webHandler) redirectOrFlash(w http.ResponseWriter, r *http.Request, location, message string) {
	h.noStore(w)
	h.setPrivateCookie(w, "flash", url.QueryEscape(message), 60)
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", location)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func csrfFromRequest(r *http.Request) string {
	cookie, err := r.Cookie(csrfCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (h *webHandler) setPrivateCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the configured HTTPS origin.
		Name: name, Value: value, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: h.deps.Production, SameSite: http.SameSiteLaxMode,
	})
}

func (h *webHandler) takeFlash(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie("flash")
	if err != nil {
		return ""
	}
	h.noStore(w)
	h.setPrivateCookie(w, "flash", "", -1)
	message, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		return ""
	}
	return message
}
