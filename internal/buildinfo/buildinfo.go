package buildinfo

// These values are replaced by release builds with -ldflags.
var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)
