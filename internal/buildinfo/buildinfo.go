// Package buildinfo contains release metadata injected at build time.
package buildinfo

// These values are replaced with -ldflags -X in release builds.
var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)

// Info is the public build metadata exposed by the API and UI.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Current returns the metadata compiled into this binary.
func Current() Info {
	return Info{Version: Version, Commit: Commit, Date: Date}
}
