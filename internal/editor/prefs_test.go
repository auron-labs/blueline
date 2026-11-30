package editor

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPrefsSaveKeepsOtherWritersChanges(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before, beforeSaved := appPrefs, savedPrefs
	t.Cleanup(func() { appPrefs, savedPrefs = before, beforeSaved })

	path, err := prefsPath()
	if err != nil {
		t.Fatal(err)
	}
	savedPrefs = map[string]json.RawMessage{} // as in a process that has not saved yet
	appPrefs.save()
	loadPrefs()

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

	appPrefs.SnapPixel = !appPrefs.SnapPixel
	appPrefs.save()

	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file = nil
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file["snapPixel"] != appPrefs.SnapPixel || file["defaultAgent"] != "Codex" || file["later"] != true {
		t.Fatalf("prefs.json = %s", raw)
	}
}
