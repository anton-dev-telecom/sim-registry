// Package version holds the application version embedded at build time.
package version

// Version is the application version. Makefile sets it from version.txt via
// -ldflags -X; plain go build keeps the default "dev".
var Version = "dev"
