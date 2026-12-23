package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestRevision(t *testing.T) {
	set := func(kv ...string) []debug.BuildSetting {
		var out []debug.BuildSetting
		for i := 0; i < len(kv); i += 2 {
			out = append(out, debug.BuildSetting{Key: kv[i], Value: kv[i+1]}) //nolint:gosec // G602: the test always passes key/value pairs
		}
		return out
	}
	cases := []struct {
		name     string
		settings []debug.BuildSetting
		want     string
	}{
		{"no vcs", nil, ""},
		{"clean", set("vcs.revision", "0123456789abcdef", "vcs.modified", "false"), "0123456789ab"},
		{"dirty", set("vcs.revision", "abc", "vcs.modified", "true"), "abc-dirty"},
	}
	for _, c := range cases {
		if got := revision(c.settings); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
