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

func TestInvalidPrefsLoadAsTheirDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	stored := []byte(`{"nudgeSmall":0,"appearance":"purple","imageSearch":"yes"}`)
	if err := os.WriteFile(path, stored, 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs(path)
	if p.NudgeSmall != 1 || p.Appearance != "system" || !p.ImageSearch {
		t.Fatalf("loaded nudgeSmall %v, appearance %q, imageSearch %v; want the defaults", p.NudgeSmall, p.Appearance, p.ImageSearch)
	}

	p.save()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(stored) {
		t.Fatalf("saving unchanged prefs rewrote prefs.json: %s", raw)
	}
}
