package domain

import "time"

// OccurrenceTime is an instant retaining its source zone and offset.
type OccurrenceTime struct{ value time.Time }

// NewOccurrenceTime requires a named zone and offset-bearing time.
func NewOccurrenceTime(value time.Time) (OccurrenceTime, error) {
	name, offset := value.Zone()
	if name == "" || offset == 0 && value.Location() == time.UTC && name != "UTC" {
		return OccurrenceTime{}, ErrInvalidTime
	}
	return OccurrenceTime{value: value}, nil
}

// Time returns the retained time value.
func (o OccurrenceTime) Time() time.Time { return o.value }

// Zone returns the retained zone name.
func (o OccurrenceTime) Zone() string { name, _ := o.value.Zone(); return name }

// OffsetSeconds returns the retained UTC offset.
func (o OccurrenceTime) OffsetSeconds() int { _, offset := o.value.Zone(); return offset }
