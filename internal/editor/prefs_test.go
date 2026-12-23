package editor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrefsSaveKeepsOtherWritersChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	first := loadPrefs(path)
	first.saved = map[string]json.RawMessage{} // as in a process that has not saved yet
	first.save()
	p := loadPrefs(path)

	// Another process changes one pref and adds one this build doesn't know.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	file["defaultAgent"], file["later"] = "Codex", true
	if raw, err = json.Marshal(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	p.SnapPixel = !p.SnapPixel
	p.save()

	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file = nil
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file["snapPixel"] != p.SnapPixel || file["defaultAgent"] != "Codex" || file["later"] != true {
		t.Fatalf("prefs.json = %s", raw)
	}
}
