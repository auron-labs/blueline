package applog

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartWritesNamedLogsAndRemovesOldOnes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	old := filepath.Join(home, ".blueline", "daemon.log")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{old, old + ".1"} {
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	stop := Start("daemon", false)
	slog.Info("hello from the test")
	stop()

	raw, err := os.ReadFile(Path("daemon"))
	if err != nil || !strings.Contains(string(raw), "hello from the test") {
		t.Fatalf("daemon.log = %q, %v", raw, err)
	}
	dir, _ := Dir()
	if _, err := os.Stat(filepath.Join(dir, "daemon-crash.log")); err != nil {
		t.Errorf("crash log: %v", err)
	}
	for _, path := range []string{old, old + ".1"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s still exists", path)
		}
	}
}
