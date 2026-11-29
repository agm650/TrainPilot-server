// Package buildinfo exposes application metadata, independently of API versions.
package buildinfo

import (
	"fmt"
	"runtime/debug"
)

// These strings are replaced by the release linker. Development builds keep
// an explicit version and recover VCS metadata when Go made it available.
var Version = "dev"
var Commit = "unknown"
var Date = "unknown"

type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

func Current() Info {
	out := Info{Version: Version, Commit: Commit, Date: Date}
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, s := range b.Settings {
			if s.Key == "vcs.revision" && out.Commit == "unknown" {
				out.Commit = s.Value
			}
			if s.Key == "vcs.time" && out.Date == "unknown" {
				out.Date = s.Value
			}
		}
	}
	return out
}
func Format(name string) string {
	v := Current()
	return fmt.Sprintf("%s version %s (commit %s, built %s)\n", name, v.Version, v.Commit, v.Date)
}
func IsVersionRequest(args []string) bool {
	return len(args) == 1 && (args[0] == "--version" || args[0] == "version" || args[0] == "-version")
}
