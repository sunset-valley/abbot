// Package version reports the build version of bot and botd.
package version

// Version is set at build time with
// -ldflags "-X github.com/sunset-valley/abbot/server/internal/version.Version=...".
var Version = "dev"
