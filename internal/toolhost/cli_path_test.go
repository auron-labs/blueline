package toolhost

import (
	"context"
	"errors"
	"maquette/internal/projects"
	"os"
	"path/filepath"
	"testing"
)

// isolateCLILookup clears MAQUETTE_CLI and the resource directory. The test
// binary is not named maquette-cli, and no maquette-cli sits beside it.
func isolateCLILookup(t *testing.T) {
	t.Helper()
	t.Setenv(CLIEnv, "")
	SetResourceDir("")
	t.Cleanup(func() { SetResourceDir("") })
}

func touch(t *testing.T, path string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCLIPathPrefersEnvironmentOverride(t *testing.T) {
	isolateCLILookup(t)
	resources := t.TempDir()
	touch(t, filepath.Join(resources, cliFile))
	SetResourceDir(resources)
	override := touch(t, filepath.Join(t.TempDir(), "custom-cli"))
	t.Setenv(CLIEnv, override)
	got, err := CLIPath()
	if err != nil || got != override {
		t.Fatalf("CLIPath = %q, %v; want %q", got, err, override)
	}
}

func TestCLIPathUsesResourceDirectory(t *testing.T) {
	isolateCLILookup(t)
	resources := t.TempDir()
	want := touch(t, filepath.Join(resources, cliFile))
	SetResourceDir(resources)
	got, err := CLIPath()
	if err != nil || got != want {
		t.Fatalf("CLIPath = %q, %v; want %q", got, err, want)
	}
}

func TestCLIPathUsesCLIBesideExecutable(t *testing.T) {
	isolateCLILookup(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(filepath.Dir(exe), cliFile)
	if _, err := os.Stat(beside); err == nil {
		t.Skip("a maquette-cli already sits beside the test binary")
	}
	touch(t, beside)
	t.Cleanup(func() {
		if err := os.Remove(beside); err != nil {
			t.Error(err)
		}
	})
	got, err := CLIPath()
	if err != nil || got != beside {
		t.Fatalf("CLIPath = %q, %v; want %q", got, err, beside)
	}
}

func TestIsCLIName(t *testing.T) {
	for path, want := range map[string]bool{
		"/a/maquette-cli": true, "/a/maquette-cli.exe": true, "/a/maquette": false, "/a/maquette-cli-old": false,
	} {
		if isCLIName(path) != want {
			t.Errorf("isCLIName(%q) = %v, want %v", path, !want, want)
		}
	}
}

func TestCLIPathIgnoresPATH(t *testing.T) {
	isolateCLILookup(t)
	onPath := t.TempDir()
	touch(t, filepath.Join(onPath, cliFile))
	t.Setenv("PATH", onPath)
	if got, err := CLIPath(); err == nil {
		t.Fatalf("CLIPath found %q through PATH", got)
	}
}

func TestStartTurnWithoutCLIRegistersNoTurn(t *testing.T) {
	isolateCLILookup(t)
	h := newTestHost(nil)
	project := projects.Project{Name: "P", Path: t.TempDir()}
	_, _, err := h.StartTurn(context.Background(), TurnStart{Project: &project, Request: "tidy"})
	if !errors.Is(err, errCLINotFound) {
		t.Fatalf("StartTurn error = %v, want %v", err, errCLINotFound)
	}
	if h.ProjectBusy(&project, "") {
		t.Fatal("a failed StartTurn left the project busy")
	}
}
