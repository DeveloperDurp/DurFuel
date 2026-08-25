package vehicle

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrConfirmationRequired identifies a mode change without explicit confirmation.
var ErrConfirmationRequired = errors.New("vehicle: confirmation required")

type (
	// FuelType identifies the vehicle fuel family.
	FuelType string
	// Currency identifies the vehicle's default ISO currency.
	Currency string
	// DistanceUnit identifies the preferred distance display unit.
	DistanceUnit string
	// VolumeUnit identifies the preferred liquid volume display unit.
	VolumeUnit string
	// EconomyUnit identifies the preferred economy orientation.
	EconomyUnit string
	// TrackingMode identifies how vehicle distance is recorded.
	TrackingMode string
)

const (
	// FuelTypeLiquid is the only supported fuel family.
	FuelTypeLiquid FuelType = "liquid"
	// CurrencyAUD is the Australian dollar.
	CurrencyAUD Currency = "AUD"
	// CurrencyCAD is the Canadian dollar.
	CurrencyCAD Currency = "CAD"
	// CurrencyCHF is the Swiss franc.
	CurrencyCHF Currency = "CHF"
	// CurrencyCNY is the Chinese yuan.
	CurrencyCNY Currency = "CNY"
	// CurrencyEUR is the euro.
	CurrencyEUR Currency = "EUR"
	// CurrencyGBP is the pound sterling.
	CurrencyGBP Currency = "GBP"
	// CurrencyHKD is the Hong Kong dollar.
	CurrencyHKD Currency = "HKD"
	// CurrencyINR is the Indian rupee.
	CurrencyINR Currency = "INR"
	// CurrencyJPY is the Japanese yen.
	CurrencyJPY Currency = "JPY"
	// CurrencyKRW is the South Korean won.
	CurrencyKRW Currency = "KRW"
	// CurrencyNOK is the Norwegian krone.
	CurrencyNOK Currency = "NOK"
	// CurrencyNZD is the New Zealand dollar.
	CurrencyNZD Currency = "NZD"
	// CurrencySEK is the Swedish krona.
	CurrencySEK Currency = "SEK"
	// CurrencySGD is the Singapore dollar.
	CurrencySGD Currency = "SGD"
	// CurrencyUSD is the United States dollar.
	CurrencyUSD Currency = "USD"
	// CurrencyZAR is the South African rand.
	CurrencyZAR Currency = "ZAR"
	// DistanceUnitKM is kilometers.
	DistanceUnitKM DistanceUnit = "km"
	// DistanceUnitMI is statute miles.
	DistanceUnitMI DistanceUnit = "mi"
	// VolumeUnitL is liters.
	VolumeUnitL VolumeUnit = "l"
	// VolumeUnitUSGallons is US liquid gallons.
	VolumeUnitUSGallons VolumeUnit = "gal_us"
	// VolumeUnitImperialGallons is imperial liquid gallons.
	VolumeUnitImperialGallons VolumeUnit = "gal_imp"
	// EconomyDistancePerVolume displays distance per volume.
	EconomyDistancePerVolume EconomyUnit = "distance_per_volume"
	// EconomyVolumePerDistance displays volume per distance.
	EconomyVolumePerDistance EconomyUnit = "volume_per_distance"
	// TrackingModeOdometer records odometer readings.
	TrackingModeOdometer TrackingMode = "odometer"
	// TrackingModeTrip records trip distances.
	TrackingModeTrip TrackingMode = "trip"
)

// Input contains parsed vehicle profile input.
type Input struct {
	Nickname     string
	Make         *string
	Model        *string
	Year         *int
	FuelType     string
	Currency     string
	DistanceUnit string
	VolumeUnit   string
	EconomyUnit  string
	Timezone     string
	Mode         string
}

// Vehicle is the owner-scoped vehicle profile returned by the service.
type Vehicle struct {
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Make         *string
	Year         *int
	Model        *string
	FuelType     FuelType
	Nickname     string
	Currency     Currency
	DistanceUnit DistanceUnit
	VolumeUnit   VolumeUnit
	EconomyUnit  EconomyUnit
	Timezone     string
	Mode         TrackingMode
	Version      int64
	OwnerID      uuid.UUID
	ID           uuid.UUID
	Retired      bool
}

// ParseFuelType parses a supported fuel family.
func ParseFuelType(value string) (FuelType, error) {
	if value == string(FuelTypeLiquid) {
		return FuelTypeLiquid, nil
	}
	return "", errors.New("vehicle: invalid fuel type")
}

// ParseCurrency parses a supported ISO currency.
func ParseCurrency(value string) (Currency, error) {
	supportedCurrencies := []Currency{
		CurrencyAUD, CurrencyCAD, CurrencyCHF, CurrencyCNY, CurrencyEUR,
		CurrencyGBP, CurrencyHKD, CurrencyINR, CurrencyJPY, CurrencyKRW,
		CurrencyNOK, CurrencyNZD, CurrencySEK, CurrencySGD, CurrencyUSD, CurrencyZAR,
	}
	for _, supported := range supportedCurrencies {
		if value == string(supported) {
			return supported, nil
		}
	}
	return "", errors.New("vehicle: invalid currency")
}

// ParseDistanceUnit parses a supported distance unit.
func ParseDistanceUnit(value string) (DistanceUnit, error) {
	if value == string(DistanceUnitKM) || value == string(DistanceUnitMI) {
		return DistanceUnit(value), nil
	}
	return "", errors.New("vehicle: invalid distance unit")
}

// ParseVolumeUnit parses a supported liquid volume unit.
func ParseVolumeUnit(value string) (VolumeUnit, error) {
	if value == string(VolumeUnitL) || value == string(VolumeUnitUSGallons) ||
		value == string(VolumeUnitImperialGallons) {
		return VolumeUnit(value), nil
	}
	return "", errors.New("vehicle: invalid volume unit")
}

// ParseEconomyUnit parses a supported economy orientation.
func ParseEconomyUnit(value string) (EconomyUnit, error) {
	if value == string(EconomyDistancePerVolume) || value == string(EconomyVolumePerDistance) {
		return EconomyUnit(value), nil
	}
	return "", errors.New("vehicle: invalid economy unit")
}

// ParseTrackingMode parses a supported tracking mode.
func ParseTrackingMode(value string) (TrackingMode, error) {
	if value == string(TrackingModeOdometer) || value == string(TrackingModeTrip) {
		return TrackingMode(value), nil
	}
	return "", errors.New("vehicle: invalid tracking mode")
}
