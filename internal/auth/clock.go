// Package auth contains credential, session, token, and authorization primitives.
package auth

import "time"

// Clock supplies current time to security services.
type Clock interface{ Now() time.Time }
