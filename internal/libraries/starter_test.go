package libraries

import (
	"maquette/internal/libraries/seed"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallStarterOnceAndNeverOverwrite(t *testing.T) {
	store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	if store.StarterInstalled() {
		t.Fatal("empty store claims the starter")
	}
	lib, installed, err := store.InstallStarter()
	if err != nil || !installed || lib.ID != seed.StarterID || lib.Revision != 1 || lib.Name != seed.Name || lib.Contract != 19 {
		t.Fatalf("install: %+v installed=%v err=%v", lib, installed, err)
	}
	if !store.StarterInstalled() {
		t.Fatal("starter not reported as installed")
	}

	// A user's edits survive a second install.
	edited := []byte("user edited")
	if err := os.WriteFile(lib.Path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.InstallStarter(); err == nil {
		t.Fatal("an unreadable installed copy must be reported, not replaced")
	}
	if got, _ := os.ReadFile(lib.Path); string(got) != string(edited) {
		t.Fatal("the installed copy was overwritten")
	}
	if err := os.WriteFile(lib.Path, seed.Starter(), 0o600); err != nil {
		t.Fatal(err)
	}
	again, installed, err := store.InstallStarter()
	if err != nil || installed || again.ID != lib.ID {
		t.Fatalf("second install: %+v installed=%v err=%v", again, installed, err)
	}
}

func TestCreateWithSealsOnceAtRevisionOne(t *testing.T) {
	store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	lib, err := store.Create("Plain")
	if err != nil || lib.Revision != 1 {
		t.Fatalf("created %+v, %v", lib, err)
	}
}
