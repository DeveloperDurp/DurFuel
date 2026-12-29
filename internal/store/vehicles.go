package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// VehicleProfile is the owner-scoped vehicle configuration stored separately from fuel entries.
type VehicleProfile struct {
	UpdatedAt    time.Time
	CreatedAt    time.Time
	ArchivedAt   *time.Time
	Model        *string
	Make         *string
	ModelYear    *int
	DistanceUnit string
	Nickname     string
	FuelType     string
	Currency     string
	VolumeUnit   string
	EconomyUnit  string
	Timezone     string
	Mode         string
	RowVersion   int64
	UserID       uuid.UUID
	ID           uuid.UUID
}

// CalculationEpoch records a confirmed tracking-mode interval.
type CalculationEpoch struct {
	StartedAt time.Time
	Mode      string
	ID        uuid.UUID
	VehicleID uuid.UUID
	UserID    uuid.UUID
}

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
		name=$3,nickname=$3,make=$4,model=$5,model_year=$6,fuel_type=$7,currency=$8,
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
	if epoch == nil {
		return s.updateVehicleProfile(ctx, profile, expectedVersion, nil)
	}
	var updated VehicleProfile
	err := s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		var updateErr error
		updated, updateErr = tx.updateVehicleProfile(txCtx, profile, expectedVersion, epoch)
		return updateErr
	})
	return updated, err
}

func (s *Store) updateVehicleProfile(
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

// GetVehicle returns a vehicle only for its owner.
func (s *Store) GetVehicle(ctx context.Context, ownerID, vehicleID uuid.UUID) (Vehicle, error) {
	row, err := s.q.GetVehicle(ctx, gen.GetVehicleParams{ID: vehicleID, UserID: ownerID})
	if err != nil {
		return Vehicle{}, mapError("get vehicle", err)
	}
	return Vehicle{
		ID: row.ID, UserID: row.UserID, Name: row.Name, Mode: row.Mode,
		ArchivedAt: timeValue(row.ArchivedAt),
		CreatedAt:  row.CreatedAt, UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}, nil
}
