package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

const vehicleProfileColumns = `id, user_id, nickname, make, model, model_year, fuel_type, currency,
distance_unit, volume_unit, economy_unit, timezone, mode, archived_at, created_at, updated_at, row_version`

const (
	createVehicleProfileSQL = `INSERT INTO vehicles
		(id,user_id,name,nickname,make,model,model_year,fuel_type,currency,
		distance_unit,volume_unit,economy_unit,timezone,mode,archived_at)
		VALUES ($1,$2,$3,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING ` + vehicleProfileColumns
	createVehicleEpochSQL = `INSERT INTO vehicle_calculation_epochs
		(id,vehicle_id,user_id,mode,started_at) VALUES ($1,$2,$3,$4,$5)`
	getVehicleProfileSQL = `SELECT ` + vehicleProfileColumns + `
		FROM vehicles WHERE id=$1 AND user_id=$2`
	updateVehicleProfileSQL = `UPDATE vehicles SET
		nickname=$3,make=$4,model=$5,model_year=$6,fuel_type=$7,currency=$8,
		distance_unit=$9,volume_unit=$10,economy_unit=$11,timezone=$12,mode=$13,
		archived_at=$14,row_version=row_version+1,updated_at=now()
		WHERE id=$1 AND user_id=$2 AND row_version=$15 RETURNING ` + vehicleProfileColumns
)

// CreateVehicleProfile stores a profile and its initial calculation epoch atomically.
func (s *Store) CreateVehicleProfile(
	ctx context.Context, profile VehicleProfile, epoch CalculationEpoch,
) (VehicleProfile, error) {
	var created VehicleProfile
	err := s.InTransaction(ctx, func(txctx context.Context, tx *Store) error {
		row := tx.db.QueryRow(txctx, createVehicleProfileSQL,
			profile.ID, profile.UserID, profile.Nickname, profile.Make,
			profile.Model, profile.ModelYear, profile.FuelType, profile.Currency,
			profile.DistanceUnit, profile.VolumeUnit, profile.EconomyUnit,
			profile.Timezone, profile.Mode, profile.ArchivedAt,
		)
		var scanErr error
		created, scanErr = scanVehicleProfile(row)
		if scanErr != nil {
			return mapError("create vehicle profile", scanErr)
		}
		if _, scanErr = tx.db.Exec(txctx, createVehicleEpochSQL,
			epoch.ID, epoch.VehicleID, epoch.UserID, epoch.Mode, epoch.StartedAt,
		); scanErr != nil {
			return mapError("create vehicle epoch", scanErr)
		}
		return nil
	})
	if err != nil {
		return VehicleProfile{}, err
	}
	return created, nil
}

// GetVehicleProfile returns a profile only for its owner.
func (s *Store) GetVehicleProfile(ctx context.Context, ownerID, vehicleID uuid.UUID) (VehicleProfile, error) {
	row := s.db.QueryRow(ctx, getVehicleProfileSQL, vehicleID, ownerID)
	profile, err := scanVehicleProfile(row)
	if err != nil {
		return VehicleProfile{}, mapError("get vehicle profile", err)
	}
	return profile, nil
}

// ListVehicleProfiles lists owner profiles, optionally excluding retired vehicles.
func (s *Store) ListVehicleProfiles(ctx context.Context, ownerID uuid.UUID, activeOnly bool) ([]VehicleProfile, error) {
	query := `SELECT ` + vehicleProfileColumns + ` FROM vehicles WHERE user_id=$1`
	if activeOnly {
		query += ` AND archived_at IS NULL`
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	rows, err := s.db.Query(ctx, query, ownerID)
	if err != nil {
		return nil, mapError("list vehicle profiles", err)
	}
	defer rows.Close()
	profiles := make([]VehicleProfile, 0)
	for rows.Next() {
		profile, scanErr := scanVehicleProfile(rows)
		if scanErr != nil {
			return nil, mapError("scan vehicle profile", scanErr)
		}
		profiles = append(profiles, profile)
	}
	rowsErr := rows.Err()
	if rowsErr != nil {
		return nil, mapError("list vehicle profiles", rowsErr)
	}
	return profiles, nil
}

// UpdateVehicleProfile applies an optimistic update and optionally starts an epoch.
func (s *Store) UpdateVehicleProfile(
	ctx context.Context, profile VehicleProfile, expectedVersion int64, epoch *CalculationEpoch,
) (VehicleProfile, error) {
	row := s.db.QueryRow(ctx, updateVehicleProfileSQL,
		profile.ID, profile.UserID, profile.Nickname, profile.Make,
		profile.Model, profile.ModelYear, profile.FuelType, profile.Currency,
		profile.DistanceUnit, profile.VolumeUnit, profile.EconomyUnit,
		profile.Timezone, profile.Mode, profile.ArchivedAt, expectedVersion,
	)
	updated, err := scanVehicleProfile(row)
	if err != nil {
		return VehicleProfile{}, s.mapVehicleProfileUpdateError(
			ctx, profile, mapError("update vehicle profile", err),
		)
	}
	if epoch != nil {
		if _, err = s.db.Exec(ctx,
			`UPDATE vehicle_calculation_epochs SET ended_at=$1 WHERE vehicle_id=$2 AND user_id=$3 AND ended_at IS NULL`,
			epoch.StartedAt, profile.ID, profile.UserID,
		); err != nil {
			return VehicleProfile{}, mapError("end vehicle epoch", err)
		}
		if _, err = s.db.Exec(ctx, createVehicleEpochSQL,
			epoch.ID, epoch.VehicleID, epoch.UserID, epoch.Mode, epoch.StartedAt,
		); err != nil {
			return VehicleProfile{}, mapError("create vehicle epoch", err)
		}
	}
	return updated, nil
}

func (s *Store) mapVehicleProfileUpdateError(
	ctx context.Context, profile VehicleProfile, mapped error,
) error {
	if !errors.Is(mapped, ErrNotFound) {
		return mapped
	}
	_, currentErr := s.GetVehicleProfile(ctx, profile.UserID, profile.ID)
	if currentErr == nil {
		return fmt.Errorf("update vehicle profile: %w", ErrConflict)
	}
	if !errors.Is(currentErr, ErrNotFound) {
		return currentErr
	}
	return mapped
}

type rowScanner interface{ Scan(...any) error }

func scanVehicleProfile(row rowScanner) (VehicleProfile, error) {
	var profile VehicleProfile
	err := row.Scan(
		&profile.ID, &profile.UserID, &profile.Nickname, &profile.Make,
		&profile.Model, &profile.ModelYear, &profile.FuelType, &profile.Currency,
		&profile.DistanceUnit, &profile.VolumeUnit, &profile.EconomyUnit,
		&profile.Timezone, &profile.Mode, &profile.ArchivedAt,
		&profile.CreatedAt, &profile.UpdatedAt, &profile.RowVersion,
	)
	return profile, err
}

// Domain converts the stored vehicle identity and lifecycle to domain values.
func (vehicle Vehicle) Domain() (domain.Vehicle, error) {
	id, err := domain.NewVehicleID(domain.RawID(vehicle.ID.String()))
	if err != nil {
		return domain.Vehicle{}, err
	}
	status := domain.NewActiveVehicle()
	if vehicle.ArchivedAt != nil {
		status = domain.NewArchivedVehicle()
	}
	return domain.NewVehicle(id, domain.NewLiquidVehicle(), status)
}

// CreateVehicle persists an owned vehicle.
func (s *Store) CreateVehicle(ctx context.Context, vehicle Vehicle) (Vehicle, error) {
	row, err := s.q.CreateVehicle(ctx, gen.CreateVehicleParams{
		ID: vehicle.ID, UserID: vehicle.UserID, Name: vehicle.Name,
		Mode: vehicle.Mode,
	})
	if err != nil {
		return Vehicle{}, mapError("create vehicle", err)
	}
	return vehicleFromCreateRow(row), nil
}

// GetVehicle returns a vehicle only for its owner.
func (s *Store) GetVehicle(ctx context.Context, ownerID, vehicleID uuid.UUID) (Vehicle, error) {
	row, err := s.q.GetVehicle(ctx, gen.GetVehicleParams{ID: vehicleID, UserID: ownerID})
	if err != nil {
		return Vehicle{}, mapError("get vehicle", err)
	}
	return vehicleFromGetRow(row), nil
}

// ListVehicles returns vehicles owned by ownerID.
func (s *Store) ListVehicles(ctx context.Context, ownerID uuid.UUID, limit int32) ([]Vehicle, error) {
	rows, err := s.q.ListVehicles(ctx, gen.ListVehiclesParams{UserID: ownerID, Limit: limit})
	if err != nil {
		return nil, mapError("list vehicles", err)
	}
	vehicles := make([]Vehicle, 0, len(rows))
	for _, row := range rows {
		vehicles = append(vehicles, vehicleFromListRow(row))
	}
	return vehicles, nil
}

// UpdateVehicle changes an owned vehicle when version matches.
func (s *Store) UpdateVehicle(
	ctx context.Context, ownerID, vehicleID uuid.UUID, name string,
	archivedAt *time.Time, version int64,
) error {
	rows, err := s.q.UpdateVehicle(ctx, gen.UpdateVehicleParams{
		ID: vehicleID, UserID: ownerID, Name: name,
		ArchivedAt: nullableTime(archivedAt), RowVersion: version,
	})
	if err != nil {
		return mapError("update vehicle", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func vehicleFromCreateRow(row gen.Vehicle) Vehicle {
	return Vehicle{
		ID: row.ID, UserID: row.UserID, Name: row.Name, Mode: row.Mode,
		EpochStartedAt: row.TrackingEpochStartedAt, ArchivedAt: timeValue(row.ArchivedAt),
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}
}

func vehicleFromGetRow(row gen.Vehicle) Vehicle {
	return Vehicle{
		ID: row.ID, UserID: row.UserID, Name: row.Name, Mode: row.Mode,
		EpochStartedAt: row.TrackingEpochStartedAt, ArchivedAt: timeValue(row.ArchivedAt),
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}
}

func vehicleFromListRow(row gen.Vehicle) Vehicle {
	return Vehicle{
		ID: row.ID, UserID: row.UserID, Name: row.Name, Mode: row.Mode,
		EpochStartedAt: row.TrackingEpochStartedAt, ArchivedAt: timeValue(row.ArchivedAt),
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		RowVersion: row.RowVersion,
	}
}
