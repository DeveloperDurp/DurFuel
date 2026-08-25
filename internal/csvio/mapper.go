package csvio

import (
	"fmt"
	"strings"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

//nolint:gocognit,gocyclo // mapping branches correspond to independent schema fields.
func mapRow(row int, values []string, indexes map[string]int) (Record, error) {
	get := func(name string) string { return unescapeCell(values[indexes[name]]) }
	if get("schema_version") != SchemaVersion {
		return Record{}, rowError(row, "schema_version", "schema_version_mismatch", nil)
	}
	vehicleID, err := domain.NewVehicleID(domain.RawID(get("vehicle_id")))
	if err != nil {
		return Record{}, parseError(row, "vehicle_id", err)
	}
	currency, err := domain.NewCurrency(domain.RawCurrency(get("currency")))
	if err != nil {
		return Record{}, parseError(row, "currency", err)
	}
	localDate, err := newLocalDate(get("local_date"))
	if err != nil {
		return Record{}, parseError(row, "local_date", err)
	}
	offsetMinutes, err := parseInt(row, "offset_minutes", get("offset_minutes"))
	if err != nil {
		return Record{}, err
	}
	occurrence, err := parseOccurrence(row, get("occurrence_time"), localDate, offsetMinutes)
	if err != nil {
		return Record{}, err
	}
	mode, err := parseMode(row, get("tracking_mode"))
	if err != nil {
		return Record{}, err
	}
	status, err := parseStatus(row, get("fill_status"))
	if err != nil {
		return Record{}, err
	}
	if strings.TrimSpace(get("vehicle_name")) == "" {
		return Record{}, rowError(row, "vehicle_name", "required", nil)
	}
	record := Record{
		VehicleID: vehicleID, VehicleName: NewText(get("vehicle_name")), Occurrence: occurrence,
		LocalDate: localDate, OffsetMinutes: offsetMinutes, TrackingMode: mode, Currency: currency,
		Status: status, FuelType: NewText(get("fuel_type")), Station: NewText(get("station")),
		Notes: NewText(get("notes")),
	}
	if tags := get("tags"); tags != "" {
		for _, tag := range strings.Split(tags, "|") {
			record.Tags = append(record.Tags, NewText(tag))
		}
	}
	volume, volumeErr := parseVolume(row, get, status)
	if volumeErr != nil {
		return Record{}, volumeErr
	}
	record.Volume = volume
	if raw := get("distance"); raw != "" {
		distance, distanceErr := parseDistance(row, raw, get("distance_unit"))
		if distanceErr != nil {
			return Record{}, distanceErr
		}
		record.Distance = &distance
	}
	if raw := get("odometer"); raw != "" {
		odometer, odometerErr := parseDistance(row, raw, get("odometer_unit"))
		if odometerErr != nil {
			return Record{}, odometerErr
		}
		record.Odometer = &odometer
	}
	if mode == TrackingDistance && record.Distance == nil || mode == TrackingOdometer && record.Odometer == nil {
		return Record{}, rowError(row, "tracking_mode", "required_measurement", nil)
	}
	record.TotalPrice, record.UnitPrice, err = parsePrices(row, get, currency)
	if err != nil {
		return Record{}, err
	}
	if raw := get("city_percentage"); raw != "" {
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
	case "odometer":
		return TrackingOdometer, nil
	default:
		return 0, rowError(row, "tracking_mode", "invalid_tracking_mode", nil)
	}
}

func parseStatus(row int, raw string) (FillStatus, error) {
	switch raw {
	case "full":
		return FillFull, nil
	case "partial":
		return FillPartial, nil
	case "missed":
		return FillMissed, nil
	default:
		return 0, rowError(row, "fill_status", "invalid_fill_status", nil)
	}
}

func parseDistance(row int, raw, unitRaw string) (domain.Distance, error) {
	var unit domain.DistanceUnit
	switch unitRaw {
	case "km":
		unit = domain.Kilometers
	case "mi":
		unit = domain.Miles
	default:
		return domain.Distance{}, rowError(row, "distance_unit", "invalid_distance_unit", nil)
	}
	distance, err := domain.NewDistance(domain.RawDecimal(raw), unit)
	if err != nil {
		return domain.Distance{}, parseError(row, "distance", err)
	}
	return distance, nil
}

func parseVolume(row int, get func(string) string, status FillStatus) (*domain.Volume, error) {
	raw := get("volume")
	if raw == "" {
		if status == FillMissed {
			return nil, nil //nolint:nilnil // missed rows intentionally have no volume.
		}
		return nil, rowError(row, "volume", "required", nil)
	}
	unit, err := domain.NewVolumeUnit(domain.RawUnit(get("volume_unit")))
	if err != nil {
		return nil, parseError(row, "volume_unit", err)
	}
	volume, err := domain.NewVolume(domain.RawDecimal(raw), unit)
	if err != nil {
		return nil, parseError(row, "volume", err)
	}
	return &volume, nil
}

func parsePrices(row int, get func(string) string, currency domain.Currency) (*domain.Money, *domain.Money, error) {
	var total, unit *domain.Money
	for _, field := range []string{"total_price", "unit_price"} {
		raw := get(field)
		if raw == "" {
			continue
		}
		money, err := domain.NewMoney(domain.RawDecimal(raw), currency)
		if err != nil {
			return nil, nil, parseError(row, field, err)
		}
		if field == "total_price" {
			total = &money
		} else {
			unit = &money
		}
	}
	return total, unit, nil
}

func unescapeCell(value string) string {
	if strings.HasPrefix(value, "'") {
		return value[1:]
	}
	return value
}
