package httpserver

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
	"gitlab.com/fueltracker/fueltracker/internal/webassets"
)

type webAccountFake struct {
	logoutErr error
	login     func(context.Context, account.LoginInput) (account.LoginOutcome, error)
}

func (f webAccountFake) Register(context.Context, account.RegisterInput) (account.RegisterOutcome, error) {
	return account.RegisterOutcome{}, nil
}
func (f webAccountFake) VerifyEmail(context.Context, string) (auth.UserID, error) { return "", nil }
func (f webAccountFake) Login(ctx context.Context, input account.LoginInput) (account.LoginOutcome, error) {
	return f.login(ctx, input)
}

func (f webAccountFake) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{}, auth.ErrSessionUnavailable
}

func (f webAccountFake) RequestPasswordReset(context.Context, string) (account.ResetResponse, error) {
	return account.ResetResponse{Message: "If an account matches that email, a reset link will be sent."}, nil
}

func (f webAccountFake) ResetPassword(context.Context, account.ResetPasswordInput) (auth.UserID, error) {
	return "", nil
}
func (f webAccountFake) Logout(context.Context, string) error { return f.logoutErr }
func (f webAccountFake) Sessions(context.Context, auth.UserID) ([]account.Session, error) {
	return nil, nil
}
func (f webAccountFake) RevokeSession(context.Context, string, auth.UserID) error { return nil }

type webVehicleFake struct {
	retireErr error
	vehicles  []vehicle.Vehicle
}

func (f webVehicleFake) ListActive(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return f.vehicles, nil
}

func (f webVehicleFake) List(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return f.vehicles, nil
}

func (f webVehicleFake) Get(_ context.Context, _ uuid.UUID, id uuid.UUID) (vehicle.Vehicle, error) {
	for _, item := range f.vehicles {
		if item.ID == id {
			return item, nil
		}
	}
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) Create(context.Context, uuid.UUID, vehicle.Input) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) UpdateWithMode(context.Context, uuid.UUID, uuid.UUID, vehicle.Input, bool, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, f.retireErr
}

func (f webVehicleFake) Reactivate(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func TestWebLoginUsesPRGAndSessionCookie(t *testing.T) {
	userID := auth.UserID(uuid.NewString())
	handler := NewWebHandler(WebDependencies{
		Account: webAccountFake{login: func(_ context.Context, input account.LoginInput) (account.LoginOutcome, error) {
			if input.Email != "person@example.com" || input.Password != "correct horse" {
				t.Fatalf("unexpected login input: %#v", input)
			}
			return account.LoginOutcome{UserID: userID, Session: auth.Session{Secret: "session-secret", ExpiresAt: time.Now().Add(time.Hour)}}, nil
		}},
		Vehicles:   webVehicleFake{},
		Production: true,
	})
	get := httptest.NewRecorder()
	getRequest := httptest.NewRequest(http.MethodGet, "/login", nil)
	getRequest.AddCookie(&http.Cookie{Name: csrfCookie, Value: ""})
	handler.ServeHTTP(get, getRequest)
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `name="csrf_token"`) {
		t.Fatalf("login form missing CSRF field: status=%d body=%s", get.Code, get.Body.String())
	}
	csrf := getResultCookie(get.Result(), "csrf_token")
	if !csrf.Secure || csrf.Value == "" || !strings.Contains(get.Body.String(), csrf.Value) {
		t.Fatal("empty CSRF cookie was not replaced and rendered securely")
	}
	post := httptest.NewRecorder()
	form := "csrf_token=" + csrf.Value + "&email=person%40example.com&password=correct+horse"
	postRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form))
	postRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRequest.AddCookie(csrf)
	handler.ServeHTTP(post, postRequest)
	if post.Code != http.StatusSeeOther || post.Header().Get("Location") != "/dashboard" {
		t.Fatalf("expected PRG redirect, got status=%d location=%q", post.Code, post.Header().Get("Location"))
	}
	if cookie := getResultCookie(post.Result(), "session"); !cookie.Secure || cookie.Value != "session-secret" {
		t.Fatal("session cookie was not issued")
	}
}

func TestWebDashboardRequiresSessionAndLoginRejectsInvalidCSRF(t *testing.T) {
	handler := NewWebHandler(WebDependencies{Account: webAccountFake{}})
	request := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	request.AddCookie(&http.Cookie{Name: "session", Value: "missing"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login" {
		t.Fatalf("expected unauthenticated redirect, got %d %q", response.Code, response.Header().Get("Location"))
	}

	login := httptest.NewRequest(http.MethodGet, "/login", nil)
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, login)
	csrf := getResultCookie(loginResponse.Result(), "csrf_token")
	post := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("csrf_token=wrong"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("HX-Request", "true")
	post.AddCookie(csrf)
	fragment := httptest.NewRecorder()
	handler.ServeHTTP(fragment, post)
	if fragment.Code != http.StatusForbidden || !strings.Contains(fragment.Body.String(), "Request could not be completed") {
		t.Fatalf("expected safe HX CSRF error, got %d %s", fragment.Code, fragment.Body.String())
	}
}

func TestWebCacheHeaders_noStore_on_sessions_reset_and_api_docs(t *testing.T) {
	handler := NewWebHandler(WebDependencies{
		Account:  webAuthAccountFake{},
		Vehicles: webVehicleFake{},
	})

	for _, path := range []string{"/sessions", "/reset?token=secret-reset", "/docs/api"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: "valid"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s Cache-Control = %q, want no-store", path, rec.Header().Get("Cache-Control"))
		}
	}

	anonDocs := httptest.NewRecorder()
	handler.ServeHTTP(anonDocs, httptest.NewRequest(http.MethodGet, "/docs/api", nil))
	if anonDocs.Code != http.StatusOK {
		t.Fatalf("anon /docs/api status = %d, want 200", anonDocs.Code)
	}
	if !strings.Contains(anonDocs.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("anon /docs/api Cache-Control = %q, want no-store", anonDocs.Header().Get("Cache-Control"))
	}
	if !strings.Contains(anonDocs.Body.String(), `<meta name="csrf-token" content="">`) {
		t.Fatalf("anon /docs/api leaked request CSRF token in HTML")
	}
}

func TestWebVehicleModeConfirmationRejectsStaleVersionAndPreservesCurrentVersion(t *testing.T) {
	vehicleID := uuid.New()
	current := vehicle.Vehicle{
		ID: vehicleID, Nickname: "Daily car", Currency: "USD",
		DistanceUnit: "mi", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume",
		Mode: vehicle.TrackingMode("odometer"), Version: 5,
	}
	handler := NewWebHandler(WebDependencies{
		Account:  webAuthAccountFake{},
		Vehicles: webVehicleFake{vehicles: []vehicle.Vehicle{current}},
	})
	csrf := &http.Cookie{Name: "csrf_token", Value: "tok"}
	session := &http.Cookie{Name: "session", Value: "valid"}

	// Stale mode-change submission must fail with 412 and never render confirm_mode or bump version.
	staleForm := "csrf_token=tok&version=3&nickname=Stale+Name&currency=USD&mode=trip&distance_unit=mi&volume_unit=gal_us&economy_unit=distance_per_volume"
	staleReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String(), strings.NewReader(staleForm))
	staleReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	staleReq.AddCookie(csrf)
	staleReq.AddCookie(session)
	staleRec := httptest.NewRecorder()
	handler.ServeHTTP(staleRec, staleReq)
	if staleRec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale vehicle mode change status = %d, want 412", staleRec.Code)
	}
	staleBody := staleRec.Body.String()
	if strings.Contains(staleBody, `name="confirm_mode"`) {
		t.Fatalf("stale vehicle mode change unexpectedly rendered confirm_mode")
	}
	if !strings.Contains(staleBody, `name="version" value="3"`) {
		t.Fatalf("stale vehicle response did not preserve submitted version 3")
	}

	// Current-version mode change prompts confirmation while preserving submitted version and fields.
	currForm := "csrf_token=tok&version=5&nickname=Updated+Car&currency=USD&mode=trip&distance_unit=mi&volume_unit=gal_us&economy_unit=distance_per_volume"
	currReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String(), strings.NewReader(currForm))
	currReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	currReq.AddCookie(csrf)
	currReq.AddCookie(session)
	currRec := httptest.NewRecorder()
	handler.ServeHTTP(currRec, currReq)
	if currRec.Code != http.StatusOK {
		t.Fatalf("current vehicle mode confirm status = %d, want 200", currRec.Code)
	}
	currBody := currRec.Body.String()
	if !strings.Contains(currBody, `name="confirm_mode" value="yes"`) || !strings.Contains(currBody, `name="version" value="5"`) {
		t.Fatalf("mode confirm form missing confirm_mode or version=5: %s", currBody)
	}
}

type webAuthAccountFake struct {
	webAccountFake
}

func (webAuthAccountFake) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{UserID: auth.UserID(uuid.NewString())}, nil
}

type webDashboardFake struct {
	err     error
	summary statistics.DashboardSummary
	calls   int
}

func (f *webDashboardFake) DashboardSummary(
	_ context.Context, _ uuid.UUID, _ []vehicle.Vehicle,
) (statistics.DashboardSummary, error) {
	f.calls++
	if f.err != nil {
		return statistics.DashboardSummary{}, f.err
	}
	return f.summary, nil
}

func TestWebDashboardRendersMetricsAndRecentActivity(t *testing.T) {
	vehicleID := uuid.New()
	emptyVehicleID := uuid.New()
	entryID := uuid.New()
	filledAt := time.Date(2026, 8, 24, 9, 30, 0, 0, time.UTC)
	dist, distUnit := "28420", "mi"
	vol, volUnit := "11.50", "gal_us"
	price, curr := "3.49", "USD"

	dashFake := &webDashboardFake{
		summary: statistics.DashboardSummary{
			TotalEntries:     3,
			LatestActivityAt: &filledAt,
			Vehicles: map[uuid.UUID]statistics.VehicleSummary{
				vehicleID: {
					EntryCount:         3,
					LatestFillAt:       &filledAt,
					LatestOdometer:     "28420",
					LatestOdometerUnit: "mi",
					AverageEconomy:     "27.826087",
					LastEconomy:        "27.826087",
					ChainStatus:        "ok",
				},
				emptyVehicleID: {
					ChainStatus:      "empty",
					ChainStatusLabel: "No fill-ups yet",
				},
			},
			RecentActivity: []statistics.RecentActivityItem{
				{
					EntryID: entryID, VehicleID: vehicleID, VehicleNickname: "Daily Commuter",
					OccurredAt: filledAt, FillStatus: "full", VehicleMode: "odometer",
					Distance: &dist, DistanceUnit: &distUnit, Volume: &vol, VolumeUnit: &volUnit,
					UnitPrice: &price, Currency: &curr,
				},
			},
		},
	}

	handler := NewWebHandler(WebDependencies{
		Account: webAuthAccountFake{},
		Vehicles: webVehicleFake{vehicles: []vehicle.Vehicle{
			{
				ID: vehicleID, Nickname: "Daily Commuter", Currency: vehicle.CurrencyUSD,
				DistanceUnit: vehicle.DistanceUnitMI, VolumeUnit: vehicle.VolumeUnitUSGallons,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
			},
			{
				ID: emptyVehicleID, Nickname: "Spare Hatch", Currency: vehicle.CurrencyEUR,
				DistanceUnit: vehicle.DistanceUnitKM, VolumeUnit: vehicle.VolumeUnitL,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
			},
		}},
		Dashboard: dashFake,
	})

	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "valid"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	if dashFake.calls != 1 {
		t.Fatalf("DashboardSummary calls = %d, want 1", dashFake.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Daily Commuter",
		"24 Aug 2026",
		"28420 mi",
		"27.83 mi/US gal",
		"No fill-ups yet",
		"Recent activity",
		"11.5 US gal",
		"3.49 USD / unit",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard HTML missing %q", want)
		}
	}
}

func TestWebDashboardDegradesGracefullyWhenSummaryFails(t *testing.T) {
	vehicleID := uuid.New()
	handler := NewWebHandler(WebDependencies{
		Account: webAuthAccountFake{},
		Vehicles: webVehicleFake{vehicles: []vehicle.Vehicle{
			{
				ID: vehicleID, Nickname: "Daily Commuter", Currency: vehicle.CurrencyUSD,
				DistanceUnit: vehicle.DistanceUnitMI, VolumeUnit: vehicle.VolumeUnitUSGallons,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
			},
		}},
		Dashboard: &webDashboardFake{err: errors.New("database timeout")},
	})

	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "valid"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard degraded status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Daily Commuter",
		"Fuel metrics are temporarily unavailable.",
		"Metrics unavailable",
		"Unavailable",
		"Log fill-up",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("degraded dashboard HTML missing %q", want)
		}
	}
	if strings.Contains(body, "No fill-ups yet") {
		t.Errorf("degraded dashboard HTML must not display misleading empty-history state")
	}
}

func getResultCookie(result *http.Response, name string) *http.Cookie {
	for _, cookie := range result.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return &http.Cookie{}
}

func TestWebFlashSurvivesSessionChangesAndHXRedirect(t *testing.T) {
	handler := NewWebHandler(WebDependencies{Account: webAuthAccountFake{}, Vehicles: webVehicleFake{}, Production: true})
	for _, test := range []struct {
		path, form, location, message string
		hx                            bool
	}{
		{"/signup", "email=me%40example.com&password=verylongpassword", "/login", "Check your email", false},
		{"/logout", "", "/login", "You are signed out.", false},
		{"/vehicles", "nickname=Truck", "/vehicles", "Vehicle saved.", true},
	} {
		req := httptest.NewRequest("POST", test.path, strings.NewReader(test.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", "test")
		req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
		if test.path != "/signup" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
		}
		if test.hx {
			req.Header.Set("HX-Request", "true")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if test.hx && (rec.Code != 204 || rec.Header().Get("HX-Redirect") != test.location || rec.Body.Len() != 0) {
			t.Fatalf("HX redirect = %d %v", rec.Code, rec.Header())
		}
		if !test.hx && (rec.Code != 303 || rec.Header().Get("Location") != test.location) {
			t.Fatalf("redirect = %d %v", rec.Code, rec.Header())
		}
		flash := getResultCookie(rec.Result(), "flash")
		checkFlashCookie(t, flash)
		next := httptest.NewRequest("GET", test.location, nil)
		next.AddCookie(flash)
		if test.hx {
			next.AddCookie(&http.Cookie{Name: sessionCookie, Value: "valid"})
		}
		page := httptest.NewRecorder()
		handler.ServeHTTP(page, next)
		if !strings.Contains(page.Body.String(), test.message) || getResultCookie(page.Result(), "flash").MaxAge != -1 {
			t.Fatalf("%s did not display and clear flash", test.path)
		}
	}
}

func TestWebOptionalRoutesAndRuntimeAssets(t *testing.T) {
	deps := WebDependencies{Account: webAuthAccountFake{}, Statistics: http.NotFoundHandler()}
	handler := RoutesWithAPIAndWeb(nil, NewWebHandler(deps))
	download := "/imports/" + uuid.NewString() + "/errors.csv"
	for _, path := range []string{"/tokens", download, "/csv/template", "/index.html", "/manifest.json", "/showcase.js"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "valid"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Errorf("%s status = %d", path, rec.Code)
		}
	}
	deps.CSV = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.PrincipalFromContext(r.Context()); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(200)
	})
	handler = RoutesWithAPIAndWeb(nil, NewWebHandler(deps))
	for _, path := range []string{download, "/app.js", "/theme.js", "/styles.css"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "valid"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 || path == download && rec.Header().Get("Content-Type") != "text/csv" {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
}

func TestOpenAPIConditionalDownload(t *testing.T) {
	handler := RoutesWithAPIAndWeb(nil, NewWebHandler(WebDependencies{}))
	docs := httptest.NewRecorder()
	handler.ServeHTTP(docs, httptest.NewRequest("GET", "/docs/api", nil))
	if docs.Header().Get("ETag") != "" {
		t.Fatal("personalized HTML carried a static validator")
	}
	for _, path := range []string{"/docs/api/openapi.yaml", "/api/openapi.yaml"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		etag := rec.Header().Get("ETag")
		if len(rec.Result().Cookies()) != 0 {
			t.Fatal("public contract set a CSRF cookie")
		}
		if len(etag) != 66 || !strings.Contains(docs.Body.String(), strings.Trim(etag, `"`)) {
			t.Fatal("contract digest missing")
		}
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("If-None-Match", etag)
		cached := httptest.NewRecorder()
		handler.ServeHTTP(cached, req)
		if cached.Code != 304 || cached.Body.Len() != 0 {
			t.Fatalf("cached %s = %d", path, cached.Code)
		}
	}
}

func TestVehicleErrorsKeepSubmittedFieldsAndVehicleList(t *testing.T) {
	id := uuid.New()
	handler := NewWebHandler(WebDependencies{Account: webAuthAccountFake{}, Vehicles: webVehicleFake{vehicles: []vehicle.Vehicle{{ID: id, Nickname: "Daily car", Version: 4}}, retireErr: store.ErrConflict}})
	for _, test := range []struct {
		suffix, form string
		markers      []string
		status       int
	}{
		{"", "version=4&year=abc&nickname=Submitted", []string{"/vehicles/" + id.String(), `name="version" value="4"`, "Submitted", "valid model year"}, 422},
		{"/retire", "version=3", []string{"Daily car", "vehicle changed"}, 412},
		{"/retire", "version=bad", []string{"Daily car"}, 422},
	} {
		req := httptest.NewRequest("POST", "/vehicles/"+id.String()+test.suffix, strings.NewReader("csrf_token=test&"+test.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "valid"})
		req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("%s = %d", test.form, rec.Code)
		}
		for _, marker := range test.markers {
			if !strings.Contains(rec.Body.String(), marker) {
				t.Errorf("%s lacks %s", test.form, marker)
			}
		}
	}
}

func checkFlashCookie(t *testing.T, flash *http.Cookie) {
	t.Helper()
	if flash == nil || !flash.Secure || !flash.HttpOnly || flash.MaxAge <= 0 || flash.SameSite != http.SameSiteLaxMode || strings.Contains(flash.Value, "secret") {
		t.Fatal("unsafe flash cookie")
	}
}

func TestFailedLogoutClearsBrowserSession(t *testing.T) {
	handler := NewWebHandler(WebDependencies{Account: webAccountFake{logoutErr: errors.New("offline")}, Production: true})
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "valid"})
	req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
	req.Header.Set("X-CSRF-Token", "test")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	expired := getResultCookie(rec.Result(), sessionCookie)
	if rec.Code != 500 || expired.MaxAge != -1 || expired.Value != "" || !expired.Secure || !expired.HttpOnly {
		t.Fatalf("logout failure did not expire session, status %d", rec.Code)
	}
}

func TestProductionFontRouteOnlyServesFonts(t *testing.T) {
	handler := RoutesWithAPIAndWeb(nil, http.NotFoundHandler())
	fonts, err := fs.Glob(webassets.Files, "dist/assets/*.woff2")
	if err != nil || len(fonts) == 0 {
		t.Fatalf("expected bundled fonts, got %v, %v", fonts, err)
	}
	for _, font := range fonts {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", strings.TrimPrefix(font, "dist"), nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("font %s returned %d", font, rec.Code)
		}
	}
	for _, path := range []string{"/assets/..%2Fmanifest.json", "/assets/..%2F", "/assets/%2E%2E"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 404 {
			t.Errorf("%s returned %d", path, rec.Code)
		}
	}
}

func TestLogoutAfterRevocationIsIdempotent(t *testing.T) {
	handler := NewWebHandler(WebDependencies{Account: webAccountFake{logoutErr: auth.ErrSessionUnavailable}, Production: true})
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "revoked"})
	req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
	req.Header.Set("X-CSRF-Token", "test")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" || getResultCookie(rec.Result(), sessionCookie).MaxAge != -1 {
		t.Fatalf("revoked session did not sign out, status %d", rec.Code)
	}
	checkFlashCookie(t, getResultCookie(rec.Result(), "flash"))
}
