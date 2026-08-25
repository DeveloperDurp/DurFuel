package httpserver

import (
	"context"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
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

// WebDependencies supplies account, vehicle, and optional browser route services.
type WebDependencies struct {
	Account     webAccount
	Vehicles    webVehicles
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
	tmpl  *template.Template
	flash map[string]string
	deps  WebDependencies
	mu    sync.Mutex
}

type webPage struct {
	Form        map[string]string
	Error       string
	CSRF        string
	User        auth.Principal
	Digest      string
	Secret      string
	Title       string
	Message     string
	Sessions    []account.Session
	Tokens      []security.PATRecord
	Vehicles    []vehicle.Vehicle
	Vehicle     vehicle.Vehicle
	ShowNav     bool
	ConfirmMode bool
	SignedIn    bool
}

// NewWebHandler constructs the authenticated HTML application handler.
func NewWebHandler(deps WebDependencies) http.Handler {
	handler := &WebHandler{deps: deps, flash: make(map[string]string)}
	source := strings.Replace(webTemplates, `{{template "content" .}}`, contentRouterTemplate(), 1)
	source = strings.ReplaceAll(source, "}}\n{{", "}}{{")
	shellPrefix := "\n{{end}}{{template \"shell\" .}}{{end}}\n"
	shellSuffix := "{{end}}{{template \"shell\" .}}{{end}}\n"
	source = strings.Replace(source, shellPrefix, shellSuffix, 1)
	source = strings.ReplaceAll(source, `name="csrf_token" value="{{.CSRF}}"`, `name="csrf_token" value="{{$.CSRF}}"`)
	for _, name := range []string{
		"landing", "signup", "login", "forgot", "reset", "message", "error",
		"dashboard", "vehicles", "vehicle-form", "sessions", "tokens", "api-docs",
	} {
		opening := `{{define "` + name + `"}}{{define "content"}}`
		replacement := `{{define "` + name + `-content"}}`
		source = strings.Replace(source, opening, replacement, 1)
		shellEnd := `{{end}}{{template "shell" .}}{{end}}`
		shellDefinition := `{{end}}{{define "` + name + `"}}{{template "shell" .}}{{end}}`
		source = strings.Replace(source, shellEnd, shellDefinition, 1)
	}
	parsed := template.Must(template.New("pages").Funcs(template.FuncMap{"scopes": func() []security.Scope {
		return []security.Scope{
			security.ScopeVehiclesRead, security.ScopeVehiclesWrite,
			security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite,
			security.ScopeStatsRead, security.ScopeExportsRead,
		}
	}}).Parse(source))
	handler.tmpl = parsed
	return handler.routes()
}

func contentRouterTemplate() string {
	routes := []struct{ title, template string }{
		{title: "Fueltracker", template: "landing"},
		{title: "Create account", template: "signup"},
		{title: "Sign in", template: "login"},
		{title: "Reset your password", template: "forgot"},
		{title: "Choose a new password", template: "reset"},
		{title: "Email verification", template: "message"},
		{title: "Request rejected", template: "error"},
		{title: "Please try again", template: "error"},
		{title: "Dashboard", template: "dashboard"},
		{title: "Vehicles", template: "vehicles"},
		{title: "Add vehicle", template: "vehicle-form"},
		{title: "Edit vehicle", template: "vehicle-form"},
		{title: "Sessions", template: "sessions"},
		{title: "Personal access tokens", template: "tokens"},
		{title: "Token created", template: "tokens"},
		{title: "API documentation", template: "api-docs"},
	}
	parts := make([]string, 0, len(routes)*3+1)
	for index, route := range routes {
		if index == 0 {
			parts = append(parts, "{{if eq .Title ")
		} else {
			parts = append(parts, "{{else if eq .Title ")
		}
		parts = append(parts, strconv.Quote(route.title), "}}{{template ")
		parts = append(parts, strconv.Quote(route.template+"-content"), " .}}")
	}
	parts = append(parts, "{{end}}")
	return strings.Join(parts, "")
}
