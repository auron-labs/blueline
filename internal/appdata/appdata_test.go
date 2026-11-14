package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := HistoryDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(t.TempDir(), "legacy")
	write := func(folder string) {
		t.Helper()
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "marker"), []byte(folder), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := MoveHistory(legacy); err != nil {
		t.Fatalf("missing legacy folder: %v", err)
	}
	write(legacy)
	if err := MoveHistory(legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); err != nil {
		t.Fatalf("history not moved: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy folder remains")
	}

	// An existing history is never overwritten.
	write(legacy)
	if err := os.WriteFile(filepath.Join(legacy, "marker"), []byte("newer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MoveHistory(legacy); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "marker")); string(got) != legacy {
		t.Fatalf("existing history replaced: %s", got)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("legacy folder removed although history exists")
	}
}
