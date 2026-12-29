package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	v1 "gitlab.com/fueltracker/fueltracker/internal/api/v1"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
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
	f.verified = false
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

func (f *fakeAccount) Login(_ context.Context, input account.LoginInput) (account.LoginOutcome, error) {
	f.mu.Lock()
	valid := f.verified && input.Email == "driver@example.test" && input.Password == f.password
	f.mu.Unlock()
	if !valid {
		return account.LoginOutcome{}, account.ErrInvalidCredentials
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
	if secret != "e2e-session" {
		return auth.Principal{}, auth.ErrUnauthenticated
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
func (*fakeAccount) Logout(context.Context, string) error { return nil }
func (f *fakeAccount) Sessions(context.Context, auth.UserID) ([]account.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sessions), nil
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

type fakeVehicles struct {
	vehicles []store.VehicleProfile
	mu       sync.Mutex
}

func (f *fakeVehicles) ListVehicleProfiles(
	_ context.Context, owner uuid.UUID, activeOnly bool,
) ([]store.VehicleProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]store.VehicleProfile, 0, len(f.vehicles))
	for _, item := range f.vehicles {
		if item.UserID == owner && (!activeOnly || item.ArchivedAt == nil) {
			result = append(result, item)
		}
	}
	return result, nil
}

func (f *fakeVehicles) GetVehicleProfile(_ context.Context, owner, id uuid.UUID) (store.VehicleProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, item := range f.vehicles {
		if item.UserID == owner && item.ID == id {
			return item, nil
		}
	}
	return store.VehicleProfile{}, store.ErrNotFound
}

func (f *fakeVehicles) CreateVehicleProfile(
	_ context.Context, profile store.VehicleProfile, _ store.CalculationEpoch,
) (store.VehicleProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	profile.RowVersion = 1
	f.vehicles = append(f.vehicles, profile)
	return profile, nil
}

func (f *fakeVehicles) UpdateVehicleProfile(
	_ context.Context, profile store.VehicleProfile, version int64, _ *store.CalculationEpoch,
) (store.VehicleProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, current := range f.vehicles {
		if current.ID != profile.ID || current.UserID != profile.UserID {
			continue
		}
		if current.RowVersion != version {
			return store.VehicleProfile{}, store.ErrConflict
		}
		profile.RowVersion = version + 1
		f.vehicles[i] = profile
		return profile, nil
	}
	return store.VehicleProfile{}, store.ErrNotFound
}

func (f *fakeVehicles) reset() { f.mu.Lock(); f.vehicles = nil; f.mu.Unlock() }

func (f *fakeVehicles) seed(owner uuid.UUID) {
	f.mu.Lock()
	f.vehicles = []store.VehicleProfile{{
		ID: uuid.MustParse("00000000-0000-0000-0000-000000000020"), UserID: owner,
		Nickname: "E2E vehicle", Currency: "USD",
		DistanceUnit: "km", VolumeUnit: "l",
		EconomyUnit: "distance_per_volume", Mode: "odometer",
		RowVersion: 1, FuelType: "liquid", Timezone: "UTC",
	}}
	f.mu.Unlock()
}

func (f *fakeVehicles) seedDashboard(owner uuid.UUID) (uuid.UUID, uuid.UUID, uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	commuterID := uuid.MustParse("00000000-0000-0000-0000-000000000031")
	vanID := uuid.MustParse("00000000-0000-0000-0000-000000000032")
	spareID := uuid.MustParse("00000000-0000-0000-0000-000000000033")
	subaru, outback, year2022 := "Subaru", "Outback", 2022
	ford, transit, year2024 := "Ford", "Transit", 2024
	f.vehicles = []store.VehicleProfile{
		{
			ID: commuterID, UserID: owner, Nickname: "Daily Commuter",
			Make: &subaru, Model: &outback, ModelYear: &year2022,
			Currency: "USD", DistanceUnit: "mi",
			VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume",
			Mode: "odometer", RowVersion: 1, FuelType: "liquid", Timezone: "UTC",
		},
		{
			ID: vanID, UserID: owner, Nickname: "Workshop Van",
			Make: &ford, Model: &transit, ModelYear: &year2024,
			Currency: "EUR", DistanceUnit: "km",
			VolumeUnit: "l", EconomyUnit: "distance_per_volume",
			Mode: "trip", RowVersion: 1, FuelType: "liquid", Timezone: "UTC",
		},
		{
			ID: spareID, UserID: owner, Nickname: "Weekend Hatch",
			Currency: "GBP", DistanceUnit: "mi",
			VolumeUnit: "gal_imp", EconomyUnit: "distance_per_volume",
			Mode: "odometer", RowVersion: 1, FuelType: "liquid", Timezone: "UTC",
		},
	}
	return commuterID, vanID, spareID
}

func (f *fakeVehicles) seedLongNickname(owner uuid.UUID) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.MustParse("00000000-0000-0000-0000-000000000034")
	f.vehicles = []store.VehicleProfile{{
		ID: id, UserID: owner,
		Nickname: "FleetMaintenanceWorkshopEmergencyResponseVehicle0042",
		Currency: "USD", DistanceUnit: "mi",
		VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume",
		Mode: "odometer", RowVersion: 1, FuelType: "liquid", Timezone: "UTC",
	}}
	return id
}

func (f *fakeVehicles) vehicleID() uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.vehicles) == 0 {
		return uuid.Nil
	}
	return f.vehicles[0].ID
}

var (
	testUser  = uuid.MustParse("00000000-0000-0000-0000-000000000019")
	otherUser = uuid.MustParse("00000000-0000-0000-0000-000000000029")
)

func main() {
	accountFake := &fakeAccount{}
	patStore := securitytest.NewPATStore()
	vehicleFake := &fakeVehicles{}
	vehicles := vehicle.NewService(vehicleFake, time.Now)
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
	statsService := statistics.NewService(entriesFake)
	statisticsRoutes := webui.NewStatisticsRoutes(webui.StatisticsConfig{
		Service: statsService, CSRF: httpserver.CookieCSRF{},
	})
	patService := security.NewPATService(patStore, clock.System{})
	web := httpserver.NewWebHandler(httpserver.WebDependencies{
		Account: accountFake, Vehicles: vehicles, Dashboard: statsService, CSV: csvRoutes,
		FuelEntries: fuelRoutes, Statistics: statisticsRoutes, PATs: patStore, PAT: &patService,
	})
	api, err := v1.Handler(v1.NewServer(v1.Dependencies{Vehicles: vehicles}), v1.Options{PAT: &patService})
	if err != nil {
		panic(err)
	}
	mounted := httpserver.RoutesWithAPIAndWeb(api, web)
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/__mailpit/reset" {
			accountFake.reset()
			patStore.Reset()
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
		if request.URL.Path == "/__e2e/seed-dashboard" {
			commuterID, vanID, spareID := vehicleFake.seedDashboard(testUser)
			entriesFake.reset()
			seedDashboardEntries(entriesFake, testUser, commuterID, vanID)
			if err := json.NewEncoder(writer).Encode(map[string]string{
				"commuterID": commuterID.String(),
				"vanID":      vanID.String(),
				"spareID":    spareID.String(),
			}); err != nil {
				return
			}
			return
		}
		if request.URL.Path == "/__e2e/seed-dashboard-long" {
			vehicleID := vehicleFake.seedLongNickname(testUser)
			entriesFake.reset()
			seedLongNicknameEntry(entriesFake, testUser, vehicleID)
			if err := json.NewEncoder(writer).Encode(map[string]string{
				"vehicleID": vehicleID.String(),
			}); err != nil {
				return
			}
			return
		}
		if request.URL.Path == "/__e2e/expire-imports" {
			csvFake.expire()
			writer.WriteHeader(http.StatusNoContent)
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
