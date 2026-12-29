package v1

import "time"

type e2eClock struct{ now time.Time }

func (clock e2eClock) Now() time.Time { return clock.now }
