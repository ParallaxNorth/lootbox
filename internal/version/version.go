// Package version holds build-time version information for lootbox.
package version

var (
	// Version is the release version, set at build time via -ldflags.
	Version = "1.0.0-dev"
	// Commit is the git commit the binary was built from.
	Commit = "none"
	// Date is the UTC build date.
	Date = "unknown"
)
