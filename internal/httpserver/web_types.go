package httpserver

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type webAccount interface {
	Register(context.Context, account.RegisterInput) (account.RegisterOutcome, error)
	VerifyEmail(context.Context, string) (auth.UserID, error)
	Login(context.Context, account.LoginInput) (account.LoginOutcome, error)
	Authenticate(context.Context, string) (auth.Principal, error)
	RequestPasswordReset(context.Context, string) (account.ResetResponse, error)
	ResetPassword(context.Context, account.ResetPasswordInput) (auth.UserID, error)
	Logout(context.Context, string) error
	LogoutAll(context.Context, auth.UserID) error
	Sessions(context.Context, auth.UserID) ([]account.Session, error)
	RevokeSession(context.Context, string, auth.UserID) error
}

type webPATs interface {
	ListPATs(context.Context, string) ([]security.PATRecord, error)
	RevokePATForOwner(context.Context, string, string, time.Time) error
}

type webVehicles interface {
	ListActive(context.Context, uuid.UUID) ([]vehicle.Vehicle, error)
	List(context.Context, uuid.UUID) ([]vehicle.Vehicle, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (vehicle.Vehicle, error)
	Create(context.Context, uuid.UUID, vehicle.Input) (vehicle.Vehicle, error)
	Update(context.Context, uuid.UUID, uuid.UUID, vehicle.Input, int64) (vehicle.Vehicle, error)
	ChangeMode(context.Context, uuid.UUID, uuid.UUID, string, bool, int64) (vehicle.Vehicle, error)
	Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error)
	Reactivate(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error)
}

type webDashboard interface {
	DashboardSummary(context.Context, uuid.UUID, []vehicle.Vehicle) (statistics.DashboardSummary, error)
}

// WebDependencies supplies account, vehicle, and optional browser route services.
type WebDependencies struct {
	Account     webAccount
	Vehicles    webVehicles
	Dashboard   webDashboard
	CSV         http.Handler
	FuelEntries http.Handler
	Statistics  http.Handler
	PATs        webPATs
	PAT         *security.PATService
	CSRFSecret  []byte
	Production  bool
}

// WebHandler serves the authenticated HTML application surface.
type WebHandler struct {
	flash map[string]string
	deps  WebDependencies
	mu    sync.Mutex
}

// NewWebHandler constructs the authenticated HTML application handler.
func NewWebHandler(deps WebDependencies) http.Handler {
	handler := &WebHandler{deps: deps, flash: make(map[string]string)}
	return handler.routes()
}
