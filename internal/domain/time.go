package domain

import "time"

// OccurrenceTime is an instant retaining its source zone and offset.
type OccurrenceTime struct{ value time.Time }

// NewOccurrenceTime requires a named zone and offset-bearing time.
func NewOccurrenceTime(value time.Time) (OccurrenceTime, error) {
	name, _ := value.Zone()
	if value.IsZero() || name == "" {
		return OccurrenceTime{}, ErrInvalidTime
	}
	return OccurrenceTime{value: value}, nil
}

// Time returns the retained time value.
func (o OccurrenceTime) Time() time.Time { return o.value }
