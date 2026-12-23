package editor

import (
	"blueline/internal/toolhost"
	"blueline/internal/toolspec"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// installEnv points HOME at a temp dir and BLUELINE_CLI at a fake CLI. It
// returns the fake CLI path and the install path.
func installEnv(t *testing.T) (cli, installed string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	cli = fakeCLI(t, "x")
	t.Setenv(toolhost.CLIEnv, cli)
	return cli, filepath.Join(home, ".local", "bin", toolspec.CLIName)
}

func fakeCLI(t *testing.T, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), toolspec.CLIName)
	script := "#!/bin/sh\necho '" + version + "'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallCreatesDirectoryAndLink(t *testing.T) {
	cli, installed := installEnv(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(installed); err != nil || got != cli {
		t.Fatalf("link = %q, %v; want %q", got, err, cli)
	}
}

func TestInstallReplacesExistingEntries(t *testing.T) {
	other := fakeCLI(t, "other")
	cases := map[string]func(t *testing.T, path string){
		"regular file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"dangling link": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(filepath.Dir(path), "gone"), path); err != nil {
				t.Fatal(err)
			}
		},
		"link to another binary": func(t *testing.T, path string) {
			if err := os.Symlink(other, path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			cli, installed := installEnv(t)
			if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
				t.Fatal(err)
			}
			setup(t, installed)
			if err := Install(); err != nil {
				t.Fatal(err)
			}
			if got, err := os.Readlink(installed); err != nil || got != cli {
				t.Fatalf("link = %q, %v; want %q", got, err, cli)
			}
			entries, _ := os.ReadDir(filepath.Dir(installed))
			if len(entries) != 1 {
				t.Fatalf("leftover entries: %v", entries)
			}
		})
	}
}

func TestStatusNotInstalled(t *testing.T) {
	installEnv(t)
	st, err := Status()
	if err != nil || st.State != NotInstalled {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestStatusInstalledViaLinkToOwnCLI(t *testing.T) {
	installEnv(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	st, err := Status()
	if err != nil || st.State != Installed {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestStatusComparesOtherCopyVersion(t *testing.T) {
	_, installed := installEnv(t)
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	same := fakeCLI(t, OurVersion())
	if err := os.Symlink(same, installed); err != nil {
		t.Fatal(err)
	}
	if st, _ := Status(); st.State != Installed {
		t.Fatalf("same version: got %+v", st)
	}
	_ = os.Remove(installed)
	older := fakeCLI(t, "blueline-cli 0.0.1")
	if err := os.Symlink(older, installed); err != nil {
		t.Fatal(err)
	}
	st, _ := Status()
	if st.State != Mismatched || st.Theirs != "blueline-cli 0.0.1" || st.Ours != OurVersion() {
		t.Fatalf("different version: got %+v", st)
	}
}

func TestStatusDanglingLinkIsMismatched(t *testing.T) {
	_, installed := installEnv(t)
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(filepath.Dir(installed), "gone"), installed); err != nil {
		t.Fatal(err)
	}
	if st, _ := Status(); st.State != Mismatched || st.Theirs != "" {
		t.Fatalf("got %+v", st)
	}
}

func TestStatusHangingCLIIsMismatchedAfterTimeout(t *testing.T) {
	_, installed := installEnv(t)
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	hang := filepath.Join(t.TempDir(), toolspec.CLIName)
	if err := os.WriteFile(hang, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hang, installed); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	st, _ := Status()
	if st.State != Mismatched {
		t.Fatalf("got %+v", st)
	}
	if elapsed := time.Since(start); elapsed > versionTimeout+2*time.Second {
		t.Fatalf("took %v", elapsed)
	}
}

// The version lines start with the command's name, which the row's title must
// not repeat.
func TestSettingsNamesAnOutOfDateCommandOnce(t *testing.T) {
	w := testWindow(&editorWindow{dash: &dashboard{}, home: true, settings: true})
	w.prefs.tab = "Integrations"
	w.dash.cli.checked = true
	w.dash.cli.status = InstallStatus{State: Mismatched, Ours: "blueline-cli 0.4.0", Theirs: "blueline-cli 0.1.0"}
	tt := newTester(w.settingsView, 1440, 900)
	if !tt.HasText("blueline-cli 0.1.0") || !tt.HasText("Out of date. This app includes 0.4.0.") {
		t.Errorf("texts %q", tt.Texts())
	}
}
