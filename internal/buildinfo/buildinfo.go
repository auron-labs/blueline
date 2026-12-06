// Package buildinfo identifies a build of Blueline. The app and blueline-cli
// share it, so two binaries match when their String values match.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// Version is the release version.
const Version = "0.3.0" // x-release-please-version

// String returns "<Version> (<revision>)", or just Version when the build
// carries no VCS revision. A modified tree gets a "-dirty" suffix.
func String() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	return format(info.Settings)
}

func format(settings []debug.BuildSetting) string {
	var revision string
	dirty := false
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if revision == "" {
		return Version
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if dirty {
		revision += "-dirty"
	}
	return Version + " (" + revision + ")"
}

// Revision returns the VCS revision String shows, or "" when the build
// carries none.
func Revision() string {
	_, revision, _ := strings.Cut(String(), " (")
	return strings.TrimSuffix(revision, ")")
}
