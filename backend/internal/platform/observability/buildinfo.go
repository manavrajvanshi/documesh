package observability

// Version and Commit are set at link time via -ldflags.
// Defaults support local development without a release build.
var (
	Version = "dev"
	Commit  = "unknown"
)
