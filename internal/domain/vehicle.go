package domain

type (
	// VehicleMode is a closed set of supported vehicle modes.
	VehicleMode interface{ vehicleMode() }
	// LiquidVehicle identifies liquid-fuel vehicles.
	LiquidVehicle struct{}
)

func (LiquidVehicle) vehicleMode() {}

// NewLiquidVehicle constructs the liquid-fuel vehicle mode.
func NewLiquidVehicle() VehicleMode { return LiquidVehicle{} }

type (
	// VehicleStatus is a closed set of vehicle lifecycle statuses.
	VehicleStatus interface{ vehicleStatus() }
	// ActiveVehicle identifies an active vehicle.
	ActiveVehicle struct{}
	// ArchivedVehicle identifies an archived vehicle.
	ArchivedVehicle struct{}
)

func (ActiveVehicle) vehicleStatus()   {}
func (ArchivedVehicle) vehicleStatus() {}

// NewActiveVehicle constructs the active status.
func NewActiveVehicle() VehicleStatus { return ActiveVehicle{} }

// NewArchivedVehicle constructs the archived status.
func NewArchivedVehicle() VehicleStatus { return ArchivedVehicle{} }

type (
	// FillStatus is a closed set of fill completeness statuses.
	FillStatus interface{ fillStatus() }
	// FullFill identifies a fill ending a full-tank interval.
	FullFill struct{}
	// PartialFill identifies a fill accumulated until a later full fill.
	PartialFill struct{}
)

func (FullFill) fillStatus()    {}
func (PartialFill) fillStatus() {}

// NewFullFill constructs the full-fill status.
func NewFullFill() FillStatus { return FullFill{} }

// NewPartialFill constructs the partial-fill status.
func NewPartialFill() FillStatus { return PartialFill{} }

type (
	// EconomyDisplayMode is a closed set of economy display orientations.
	EconomyDisplayMode interface{ displayMode() }
	// DistancePerVolume displays distance divided by volume.
	DistancePerVolume struct{}
	// VolumePerDistance displays volume divided by distance.
	VolumePerDistance struct{}
)

func (DistancePerVolume) displayMode() {}
func (VolumePerDistance) displayMode() {}

// NewDistancePerVolume constructs the distance-per-volume display mode.
func NewDistancePerVolume() EconomyDisplayMode { return DistancePerVolume{} }

// NewVolumePerDistance constructs the volume-per-distance display mode.
func NewVolumePerDistance() EconomyDisplayMode { return VolumePerDistance{} }

// Vehicle is the typed identity, mode, and lifecycle state of a vehicle.
type Vehicle struct { //nolint:govet // sealed interfaces preserve the variant contracts.
	ID     VehicleID
	Mode   VehicleMode
	Status VehicleStatus
}

// NewVehicle constructs a vehicle from parsed values.
func NewVehicle(id VehicleID, mode VehicleMode, status VehicleStatus) (Vehicle, error) {
	if id.String() == "" {
		return Vehicle{}, ErrEmptyValue
	}
	if mode == nil || status == nil {
		return Vehicle{}, ErrEmptyValue
	}
	return Vehicle{ID: id, Mode: mode, Status: status}, nil
}
