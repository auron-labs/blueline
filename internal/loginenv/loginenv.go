// Package loginenv gives a Finder- or Dock-launched app the environment the
// user's terminal would have. launchd starts apps with a minimal environment
// (PATH=/usr/bin:/bin:/usr/sbin:/sbin), so tools installed by Homebrew, mise,
// npm and the like cannot be found. Apply does nothing on other systems.
package loginenv

import (
	"bytes"
	"strings"
)

const (
	startMarker = "__BLUELINE_ENV_START__"
	endMarker   = "__BLUELINE_ENV_END__"
)

// parse extracts NAME=value pairs from the NUL-separated block between the
// markers, ignoring any output the shell's startup files printed around it.
func parse(out []byte) map[string]string {
	env := map[string]string{}
	start := bytes.LastIndex(out, []byte(startMarker))
	if start < 0 {
		return env
	}
	block := out[start+len(startMarker):]
	before, _, ok := bytes.Cut(block, []byte(endMarker))
	if !ok {
		return env
	}
	for entry := range strings.SplitSeq(string(before), "\x00") {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}
