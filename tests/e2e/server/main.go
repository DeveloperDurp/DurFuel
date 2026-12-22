package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
	webui "gitlab.com/fueltracker/fueltracker/internal/web"
)

type fakeAccount struct {
	password string
	sessions []account.Session
	mu       sync.Mutex
	verified bool
}

func (f *fakeAccount) Register(_ context.Context, input account.RegisterInput) (account.RegisterOutcome, error) {
	f.mu.Lock()
	f.password = input.Password
	f.mu.Unlock()
	return account.RegisterOutcome{UserID: auth.UserID(testUser.String())}, nil
}

func (f *fakeAccount) reset() {
	f.mu.Lock()
	f.verified = true
	f.password = "new correct horse"
	f.sessions = []account.Session{{
		ID:        uuid.MustParse("00000000-0000-0000-0000-000000000021"),
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}}
	f.mu.Unlock()
}

func (f *fakeAccount) VerifyEmail(context.Context, string) (auth.UserID, error) {
	f.mu.Lock()
	f.verified = true
	f.mu.Unlock()
	return auth.UserID(testUser.String()), nil
}

func (*fakeAccount) CurrentUser(context.Context, auth.UserID) (account.User, error) {
	email, err := auth.NewEmail("driver@example.test")
	if err != nil {
		return account.User{}, err
	}
	return account.User{ID: auth.UserID(testUser.String()), Email: email, Verified: true}, nil
}

func (f *fakeAccount) Login(_ context.Context, input account.LoginInput) (account.LoginOutcome, error) {
	f.mu.Lock()
	valid := f.verified && input.Email == "driver@example.test" && input.Password == f.password
	f.mu.Unlock()
	if !valid {
		return account.LoginOutcome{}, auth.ErrInvalidCredentials
	}
	return account.LoginOutcome{
		UserID:  auth.UserID(testUser.String()),
		Session: auth.Session{Secret: "e2e-session", ExpiresAt: time.Now().Add(time.Hour)},
	}, nil
}

func (*fakeAccount) Authenticate(_ context.Context, secret string) (auth.Principal, error) {
	if secret == "other-session" {
		return auth.Principal{UserID: auth.UserID(otherUser.String())}, nil
	}
	return auth.Principal{UserID: auth.UserID(testUser.String())}, nil
}

func (*fakeAccount) RequestPasswordReset(context.Context, string) (account.ResetResponse, error) {
	return account.ResetResponse{Message: "If an account matches that email, a reset link will be sent."}, nil
}

func (f *fakeAccount) ResetPassword(_ context.Context, input account.ResetPasswordInput) (auth.UserID, error) {
	f.mu.Lock()
	f.password = input.Password
	f.mu.Unlock()
	return auth.UserID(testUser.String()), nil
}
func (*fakeAccount) Logout(context.Context, string) error         { return nil }
func (*fakeAccount) LogoutAll(context.Context, auth.UserID) error { return nil }
func (*fakeAccount) Sessions(context.Context, auth.UserID) ([]account.Session, error) {
	return []account.Session{{
		ID:        uuid.MustParse("00000000-0000-0000-0000-000000000021"),
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}}, nil
}

func (f *fakeAccount) RevokeSession(_ context.Context, sessionID string, _ auth.UserID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for index := range f.sessions {
		if f.sessions[index].ID.String() == sessionID {
			now := time.Now()
			f.sessions[index].RevokedAt = &now
			return nil
		}
	}
	return errors.New("session not found")
}

type fakePATStore struct {
	records []security.PATRecord
	mu      sync.Mutex
}

func (f *fakePATStore) CreatePAT(_ context.Context, record security.PATRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, record)
	return nil
}

func (f *fakePATStore) FindPATByHash(_ context.Context, hash string) (security.PATRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, record := range f.records {
		if record.TokenHash == hash {
			return record, nil
		}
	}
	return security.PATRecord{}, security.ErrInvalidPAT
}

func (f *fakePATStore) TouchPAT(_ context.Context, id string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for index := range f.records {
		if f.records[index].ID == id {
			f.records[index].LastUsedAt = now
			return nil
		}
	}
	return security.ErrInvalidPAT
}

func (f *fakePATStore) RevokePAT(_ context.Context, id string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for index := range f.records {
		if f.records[index].ID == id {
			f.records[index].RevokedAt = now
			return nil
		}
	}
	return errors.New("token not found")
}

func (f *fakePATStore) ListPATs(_ context.Context, userID string) ([]security.PATRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]security.PATRecord, 0, len(f.records))
	for _, record := range f.records {
		if record.Principal == userID {
			result = append(result, record)
		}
	}
	return result, nil
}

func (f *fakePATStore) RevokePATForOwner(_ context.Context, userID, id string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for index := range f.records {
		if f.records[index].Principal == userID && f.records[index].ID == id {
			f.records[index].RevokedAt = now
			return nil
		}
	}
	return errors.New("token not found")
}

type fakeVehicles struct {
	vehicle vehicle.Vehicle
	mu      sync.Mutex
}

func (f *fakeVehicles) ListActive(_ context.Context, owner uuid.UUID) ([]vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vehicle.ID == uuid.Nil || f.vehicle.OwnerID != owner || f.vehicle.Retired {
		return nil, nil
	}
	return []vehicle.Vehicle{f.vehicle}, nil
}

func (f *fakeVehicles) List(_ context.Context, owner uuid.UUID) ([]vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vehicle.ID == uuid.Nil || f.vehicle.OwnerID != owner {
		return nil, nil
	}
	return []vehicle.Vehicle{f.vehicle}, nil
}

func (f *fakeVehicles) Get(_ context.Context, owner uuid.UUID, vehicleID uuid.UUID) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vehicle.ID == uuid.Nil || f.vehicle.ID != vehicleID || f.vehicle.OwnerID != owner {
		return vehicle.Vehicle{}, errors.New("not found")
	}
	return f.vehicle, nil
}

func (f *fakeVehicles) Create(_ context.Context, owner uuid.UUID, input vehicle.Input) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vehicle = vehicle.Vehicle{
		ID: uuid.New(), OwnerID: owner, Nickname: input.Nickname,
		Make: input.Make, Model: input.Model, Year: input.Year,
		Currency: vehicle.Currency(input.Currency), DistanceUnit: vehicle.DistanceUnit(input.DistanceUnit),
		VolumeUnit: vehicle.VolumeUnit(input.VolumeUnit), EconomyUnit: vehicle.EconomyUnit(input.EconomyUnit),
		Mode: vehicle.TrackingMode(input.Mode), Version: 1,
	}
	return f.vehicle, nil
}

func (f *fakeVehicles) Update(
	_ context.Context, _ uuid.UUID, _ uuid.UUID, input vehicle.Input, version int64,
) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vehicle.Nickname = input.Nickname
	f.vehicle.Make = input.Make
	f.vehicle.Model = input.Model
	f.vehicle.Year = input.Year
	f.vehicle.Version = version + 1
	return f.vehicle, nil
}

func (f *fakeVehicles) ChangeMode(
	_ context.Context, _ uuid.UUID, _ uuid.UUID, mode string, _ bool, version int64,
) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vehicle.Mode, f.vehicle.Version = vehicle.TrackingMode(mode), version+1
	return f.vehicle, nil
}

func (f *fakeVehicles) Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vehicle.Retired = true
	return f.vehicle, nil
}

func (f *fakeVehicles) Reactivate(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vehicle.Retired = false
	return f.vehicle, nil
}
func (f *fakeVehicles) reset() { f.mu.Lock(); f.vehicle = vehicle.Vehicle{}; f.mu.Unlock() }
func (f *fakeVehicles) seed(owner uuid.UUID) {
	f.mu.Lock()
	f.vehicle = vehicle.Vehicle{
		ID: uuid.MustParse("00000000-0000-0000-0000-000000000020"), OwnerID: owner,
		Nickname: "E2E vehicle", Currency: vehicle.CurrencyUSD,
		DistanceUnit: vehicle.DistanceUnitKM, VolumeUnit: vehicle.VolumeUnitL,
		EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
		Version: 1,
	}
	f.mu.Unlock()
}

func (f *fakeVehicles) vehicleID() uuid.UUID { f.mu.Lock(); defer f.mu.Unlock(); return f.vehicle.ID }

var (
	testUser  = uuid.MustParse("00000000-0000-0000-0000-000000000019")
	otherUser = uuid.MustParse("00000000-0000-0000-0000-000000000029")
)

func main() {
	accountFake := &fakeAccount{}
	patStore := &fakePATStore{}
	vehicleFake := &fakeVehicles{}
	entriesFake := newFakeFuelEntries()
	csvFake := newFakeCSV(vehicleFake)
	accountFake.reset()
	fuelService := fuelentry.NewService(entriesFake, time.Now)
	fuelRoutes := webui.NewFuelEntryRoutes(webui.FuelEntryConfig{
		Service: fuelService, CSRF: httpserver.CookieCSRF{},
	})
	csvRoutes := webui.NewCSVRoutes(webui.CSVConfig{
		Importer: csvFake, Exporter: csvFake, Vehicles: csvFake, CSRF: httpserver.CookieCSRF{},
	})
	statisticsRoutes := webui.NewStatisticsRoutes(webui.StatisticsConfig{Service: statistics.NewService(entriesFake)})
	patService := security.NewPATService(patStore, fixtureClock{})
	web := httpserver.NewWebHandler(httpserver.WebDependencies{
		Account: accountFake, Vehicles: vehicleFake, CSV: csvRoutes,
		FuelEntries: fuelRoutes, Statistics: statisticsRoutes, PATs: patStore, PAT: &patService,
	})
	mounted := httpserver.RoutesWithAPIAndWeb(nil, web)
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v1/vehicles" {
			if !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer ft_pat_") {
				writer.WriteHeader(http.StatusUnauthorized)
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"items":[]}`))
			return
		}
		if request.URL.Path == "/__mailpit/reset" {
			accountFake.reset()
			vehicleFake.reset()
			entriesFake.reset()
			csvFake.reset()
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		if request.URL.Path == "/__e2e/seed-fuel" {
			vehicleFake.seed(testUser)
			entriesFake.reset()
			entriesFake.setDuplicate(false)
			if err := json.NewEncoder(writer).Encode(map[string]string{
				"vehicleID": vehicleFake.vehicleID().String(),
			}); err != nil {
				return
			}
			return
		}
		if request.URL.Path == "/__e2e/duplicate" {
			entriesFake.setDuplicate(true)
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		if request.URL.Path == "/__mailpit/messages" {
			if err := json.NewEncoder(writer).Encode(map[string]string{
				"verificationToken": "verify-driver", "resetToken": "reset-driver",
			}); err != nil {
				return
			}
			return
		}
		if strings.HasPrefix(request.URL.Path, "/imports/") {
			request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{
				UserID: auth.UserID(testUser.String()),
			}))
			csvRoutes.ServeHTTP(writer, request)
			return
		}
		mounted.ServeHTTP(writer, request)
	})
	address := os.Getenv("E2E_ADDR")
	if address == "" {
		address = ":4173"
	}
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}

type fixtureClock struct{}

func (fixtureClock) Now() time.Time { return time.Now().UTC() }
