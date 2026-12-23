package libraries

import (
	"blueline/internal/libraries/seed"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallStarterOnceAndNeverOverwrite(t *testing.T) {
	for _, starter := range seed.Starters {
		t.Run(starter.Key, func(t *testing.T) {
			store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
			if store.StarterInstalled(starter) {
				t.Fatal("empty store claims the starter")
			}
			lib, installed, err := store.InstallStarter(starter)
			if err != nil || !installed || lib.ID != starter.ID || lib.Revision != 1 || lib.Name != starter.Name || lib.Contract == 0 {
				t.Fatalf("install: %+v installed=%v err=%v", lib, installed, err)
			}
			if !store.StarterInstalled(starter) {
				t.Fatal("starter not reported as installed")
			}

			// A user's edits survive a second install.
			edited := []byte("user edited")
			if err := os.WriteFile(lib.Path, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := store.InstallStarter(starter); err == nil {
				t.Fatal("an unreadable installed copy must be reported, not replaced")
			}
			if got, _ := os.ReadFile(lib.Path); string(got) != string(edited) {
				t.Fatal("the installed copy was overwritten")
			}
			if err := os.WriteFile(lib.Path, starter.Document(), 0o600); err != nil {
				t.Fatal(err)
			}
			again, installed, err := store.InstallStarter(starter)
			if err != nil || installed || again.ID != lib.ID {
				t.Fatalf("second install: %+v installed=%v err=%v", again, installed, err)
			}
		})
	}
}

func TestStartersInstallSideBySide(t *testing.T) {
	store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	for _, starter := range seed.Starters {
		if _, _, err := store.InstallStarter(starter); err != nil {
			t.Fatal(err)
		}
	}
	libs, err := store.List()
	if err != nil || len(libs) != len(seed.Starters) {
		t.Fatalf("listed %d libraries, want %d: %v", len(libs), len(seed.Starters), err)
	}
}

func TestCreateWithSealsOnceAtRevisionOne(t *testing.T) {
	store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	lib, err := store.CreateWith("Plain", nil)
	if err != nil || lib.Revision != 1 {
		t.Fatalf("created %+v, %v", lib, err)
	}
}
