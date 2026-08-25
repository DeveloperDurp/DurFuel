package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type webAccountFake struct {
	login func(context.Context, account.LoginInput) (account.LoginOutcome, error)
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
func (f webAccountFake) Logout(context.Context, string) error         { return nil }
func (f webAccountFake) LogoutAll(context.Context, auth.UserID) error { return nil }
func (f webAccountFake) Sessions(context.Context, auth.UserID) ([]account.Session, error) {
	return nil, nil
}
func (f webAccountFake) RevokeSession(context.Context, string, auth.UserID) error { return nil }

type webVehicleFake struct {
	vehicles []vehicle.Vehicle
}

func (f webVehicleFake) ListActive(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return f.vehicles, nil
}

func (f webVehicleFake) List(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return f.vehicles, nil
}

func (f webVehicleFake) Get(context.Context, uuid.UUID, uuid.UUID) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) Create(context.Context, uuid.UUID, vehicle.Input) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) Update(context.Context, uuid.UUID, uuid.UUID, vehicle.Input, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) ChangeMode(context.Context, uuid.UUID, uuid.UUID, string, bool, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
}

func (f webVehicleFake) Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, nil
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
		Production: false,
	})
	get := httptest.NewRecorder()
	getRequest := httptest.NewRequest(http.MethodGet, "/login", nil)
	handler.ServeHTTP(get, getRequest)
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `name="csrf_token"`) {
		t.Fatalf("login form missing CSRF field: status=%d body=%s", get.Code, get.Body.String())
	}
	csrf := getResultCookie(get.Result(), "csrf_token")
	post := httptest.NewRecorder()
	form := "csrf_token=" + csrf.Value + "&email=person%40example.com&password=correct+horse"
	postRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form))
	postRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRequest.AddCookie(csrf)
	handler.ServeHTTP(post, postRequest)
	if post.Code != http.StatusSeeOther || post.Header().Get("Location") != "/dashboard" {
		t.Fatalf("expected PRG redirect, got status=%d location=%q", post.Code, post.Header().Get("Location"))
	}
	if getResultCookie(post.Result(), "session").Value != "session-secret" {
		t.Fatal("session cookie was not issued")
	}
}

func TestWebDashboardRejectsMissingCSRFAndHXReturnsFragment(t *testing.T) {
	userID := uuid.New()
	handler := NewWebHandler(WebDependencies{Account: webAccountFake{}, Vehicles: webVehicleFake{vehicles: []vehicle.Vehicle{{ID: userID, OwnerID: userID, Nickname: "Daily car"}}}})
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
		t.Fatalf("expected safe HX CSRF fragment, got %d %s", fragment.Code, fragment.Body.String())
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
