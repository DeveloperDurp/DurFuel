package migrations

import "embed"

// Files is the immutable migration set shipped with the application binary.
//
//go:embed *.sql
var Files embed.FS
