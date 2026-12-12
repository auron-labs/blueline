package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"os"
	"path/filepath"
	"testing"
)

func parseFixture(t *testing.T, name string) *ble.Document {
	t.Helper()
	f, err := os.Open(filepath.Join("../../fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	d, err := ble.Parse(f, "../../fixtures")
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return d
}

func writeSystemFixture(t *testing.T, dir, name string) string { //nolint:unparam // callers pass the system name for readability
	t.Helper()
	d := ble.NewDesignSystem(name)
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.AddChild(nil, ble.NewNode("button", "frame", map[string]any{"reusable": true, "width": 120, "height": 40}))
	path := filepath.Join(dir, name+".lib.ble")
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type recordedVersion struct {
	data   []byte
	reason history.Reason
}

func recordVersions(h *Host) map[string][]recordedVersion {
	versions := map[string][]recordedVersion{}
	testEnv(h).record = func(path string, data []byte, reason history.Reason) {
		versions[path] = append(versions[path], recordedVersion{data, reason})
	}
	return versions
}

const interchangeFixture = `{
 "color":{"$type":"color","accent":{"$value":{"colorSpace":"srgb","components":[0.71,0.66,0.86],"alpha":0.5}},"action":{"$value":"{color.accent}","$description":"Main action."}},
 "space":{"$type":"dimension","md":{"$value":{"value":16,"unit":"px"}}},
 "type":{"family":{"$type":"fontFamily","$value":"DejaVu Sans"},"weight":{"$type":"fontWeight","$value":450}},
 "ratio":{"$type":"number","$value":0.75},"untyped":{"$value":"{color.action}"}
}`
