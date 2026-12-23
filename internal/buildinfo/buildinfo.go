// Package buildinfo identifies a build of Blueline. The app and blueline-cli
// share it, so two binaries match when their String values match.
package buildinfo

import "runtime/debug"

// Version is the release version.
const Version = "0.5.0" // x-release-please-version

// String returns "<Version> (<revision>)", or just Version when the build
// carries no VCS revision.
func String() string {
	if revision := Revision(); revision != "" {
		return Version + " (" + revision + ")"
	}
	return Version
}

// Revision returns the build's VCS revision, shortened, with a "-dirty" suffix
// for a modified tree; "" when the build carries none.
func Revision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return revision(info.Settings)
}

func revision(settings []debug.BuildSetting) string {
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
		return ""
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if dirty {
		revision += "-dirty"
	}
	return revision
}
