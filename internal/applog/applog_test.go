package applog

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartWritesNamedLogs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))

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
}

func TestSetDebugSwitchesDebugRecordsWithoutRestarting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))

	stop := Start("debug", false)
	slog.Debug("before debug")
	SetDebug(true)
	slog.Debug("during debug", "event", JSON{map[string]int{"n": 1}})
	SetDebug(false)
	slog.Debug("after debug")
	stop()

	raw, err := os.ReadFile(Path("debug"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw)
	if strings.Contains(log, "before debug") || strings.Contains(log, "after debug") {
		t.Errorf("debug records written while debug was off:\n%s", log)
	}
	if !strings.Contains(log, `msg="during debug" event="{\"n\":1}"`) {
		t.Errorf("debug record missing while debug was on:\n%s", log)
	}
}
