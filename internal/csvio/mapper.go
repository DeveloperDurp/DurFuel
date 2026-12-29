package csvio

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

//nolint:gocognit,gocyclo // mapping branches correspond to independent schema fields.
func mapRow(row int, values []string) (Record, error) {
	if values[colSchemaVersion] != SchemaVersion {
		return Record{}, rowError(row, "schema_version", "schema_version_mismatch", nil)
	}
	vehicleID, err := domain.NewVehicleID(domain.RawID(unescapeCell(values[colVehicleID])))
	if err != nil {
		return Record{}, parseError(row, "vehicle_id", err)
	}
	currency, err := domain.NewCurrency(domain.RawCurrency(values[colCurrency]))
	if err != nil {
		return Record{}, parseError(row, "currency", err)
	}
	localDate, err := newLocalDate(values[colLocalDate])
	if err != nil {
		return Record{}, parseError(row, "local_date", err)
	}
	offsetMinutes, err := strconv.Atoi(values[colOffsetMinutes])
	if err != nil {
		return Record{}, parseError(row, "offset_minutes", err)
	}
	occurrence, err := parseOccurrence(row, values[colOccurrenceTime], localDate, offsetMinutes)
	if err != nil {
		return Record{}, err
	}
	mode, err := parseMode(row, values[colTrackingMode])
	if err != nil {
		return Record{}, err
	}
	status, err := ParseFillStatus(values[colFillStatus])
	if err != nil {
		return Record{}, rowError(row, "fill_status", "invalid_fill_status", err)
	}
	name := unescapeCell(values[colVehicleName])
	if strings.TrimSpace(name) == "" {
		return Record{}, rowError(row, "vehicle_name", "required", nil)
	}
	record := Record{
		VehicleID: vehicleID, VehicleName: name, Occurrence: occurrence,
		LocalDate: localDate, OffsetMinutes: offsetMinutes, TrackingMode: mode, Currency: currency,
		Status: status, FuelType: unescapeCell(values[colFuelType]), Station: unescapeCell(values[colStation]),
		Notes: unescapeCell(values[colNotes]),
	}
	if tags := unescapeCell(values[colTags]); tags != "" {
		record.Tags = strings.Split(tags, "|")
	}
	volume, volumeErr := parseVolume(row, values, status)
	if volumeErr != nil {
		return Record{}, volumeErr
	}
	record.Volume = volume
	record.Distance, err = parseDistance(row, values, colDistance, colDistanceUnit)
	if err != nil {
		return Record{}, err
	}
	record.Odometer, err = parseDistance(row, values, colOdometer, colOdometerUnit)
	if err != nil {
		return Record{}, err
	}
	if mode == TrackingNone && (record.Distance != nil || record.Odometer != nil ||
		values[colDistanceUnit] != "" || values[colOdometerUnit] != "") {
		return Record{}, rowError(row, "tracking_mode", "unexpected_measurement", nil)
	}
	if mode == TrackingDistance && record.Distance == nil || mode == TrackingOdometer && record.Odometer == nil {
		return Record{}, rowError(row, "tracking_mode", "required_measurement", nil)
	}
	record.TotalPrice, record.UnitPrice, err = parsePrices(row, values, currency)
	if err != nil {
		return Record{}, err
	}
	if raw := values[colCityPercentage]; raw != "" {
		percentage, percentageErr := domain.NewDecimal(domain.RawDecimal(raw))
		if percentageErr != nil {
			return Record{}, parseError(row, "city_percentage", percentageErr)
		}
		record.CityPercent = &percentage
	}
	return record, nil
}

func parseOccurrence(row int, raw string, date LocalDate, offsetMinutes int) (domain.OccurrenceTime, error) {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return domain.OccurrenceTime{}, parseError(row, "occurrence_time", err)
	}
	_, offset := parsed.Zone()
	if offset != offsetMinutes*60 || parsed.Format("2006-01-02") != date.String() {
		return domain.OccurrenceTime{}, rowError(row, "occurrence_time", "date_offset_mismatch", nil)
	}
	zone := time.FixedZone(fmt.Sprintf("offset%+d", offsetMinutes), offset)
	value := time.Date(
		parsed.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(),
		parsed.Second(), parsed.Nanosecond(), zone,
	)
	occurrence, err := domain.NewOccurrenceTime(value)
	if err != nil {
		return domain.OccurrenceTime{}, parseError(row, "occurrence_time", err)
	}
	return occurrence, nil
}

func parseMode(row int, raw string) (TrackingMode, error) {
	switch raw {
	case "distance":
		return TrackingDistance, nil
	case "none":
		return TrackingNone, nil
	case "odometer":
		return TrackingOdometer, nil
	default:
		return 0, rowError(row, "tracking_mode", "invalid_tracking_mode", nil)
	}
}

// ParseFillStatus maps the stored and portable fill status tokens.
func ParseFillStatus(raw string) (FillStatus, error) {
	switch raw {
	case "full":
		return FillFull, nil
	case "partial":
		return FillPartial, nil
	case "missed":
		return FillMissed, nil
	default:
		return 0, fmt.Errorf("invalid fill status %q", raw)
	}
}

func parseDistance(row int, values []string, field, unitField int) (*domain.Distance, error) {
	if values[field] == "" {
		return nil, nil //nolint:nilnil // Optional measurement.
	}
	unit, err := domain.NewDistanceUnit(domain.RawUnit(values[unitField]))
	if err != nil {
		return nil, rowError(row, columns[unitField], "invalid_distance_unit", err)
	}
	distance, err := domain.NewDistance(domain.RawDecimal(values[field]), unit)
	if err != nil {
		return nil, parseError(row, columns[field], err)
	}
	return &distance, nil
}

func parseVolume(row int, values []string, status FillStatus) (*domain.Volume, error) {
	raw := values[colVolume]
	if raw == "" {
		if status == FillMissed {
			return nil, nil //nolint:nilnil // missed rows intentionally have no volume.
		}
		return nil, rowError(row, "volume", "required", nil)
	}
	unit, err := domain.NewVolumeUnit(domain.RawUnit(values[colVolumeUnit]))
	if err != nil {
		return nil, parseError(row, "volume_unit", err)
	}
	volume, err := domain.NewVolume(domain.RawDecimal(raw), unit)
	if err != nil {
		return nil, parseError(row, "volume", err)
	}
	return &volume, nil
}

func parsePrices(row int, values []string, currency domain.Currency) (*domain.Money, *domain.Money, error) {
	var total, unit *domain.Money
	for _, field := range []int{colTotalPrice, colUnitPrice} {
		raw := values[field]
		if raw == "" {
			continue
		}
		money, err := domain.NewMoney(domain.RawDecimal(raw), currency)
		if err != nil {
			return nil, nil, parseError(row, columns[field], err)
		}
		if field == colTotalPrice {
			total = &money
		} else {
			unit = &money
		}
	}
	return total, unit, nil
}

func unescapeCell(value string) string {
	if len(value) > 1 && value[0] == '\'' && needsEscape(value[1:]) {
		return value[1:]
	}
	return value
}
