package projects

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// signals performs a change and waits for the watch to tell of it.
func signals(t *testing.T, w *Watch, what string, change func() error) {
	t.Helper()
	// Let the signals of the previous change pass.
	for quiet := false; !quiet; {
		select {
		case <-w.C:
		case <-time.After(3 * settleDelay):
			quiet = true
		}
	}
	if err := change(); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	select {
	case <-w.C:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: no signal", what)
	}
}

func TestWatchSignalsChangesToAProject(t *testing.T) {
	p := registered(t)
	if err := os.MkdirAll(filepath.Join(p.Path, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	head := filepath.Join(p.Path, ".git", "HEAD")
	if err := os.WriteFile(head, []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := NewWatch(p.Path)
	defer w.Close()
	if runtime.GOOS == "linux" && w.Polling() {
		t.Fatal("polling a local folder")
	}

	design := DesignDir(p.Path)
	nested := filepath.Join(design, "screens", "mobile")
	signals(t, w, "create .blueline", func() error { return os.Mkdir(design, 0o700) })
	signals(t, w, "create folders", func() error { return os.MkdirAll(nested, 0o700) })
	file := filepath.Join(nested, "home.ble")
	signals(t, w, "create a design in a new folder", func() error { return os.WriteFile(file, []byte(emptyDesign), 0o600) })
	signals(t, w, "rewrite it", func() error { return os.WriteFile(file, []byte(emptyDesign+"\n"), 0o600) })
	signals(t, w, "rename it", func() error { return os.Rename(file, filepath.Join(nested, "start.ble")) })
	renamed := filepath.Join(design, "screens", "phone")
	signals(t, w, "rename a folder", func() error { return os.Rename(nested, renamed) })
	signals(t, w, "delete a design in the renamed folder", func() error { return os.Remove(filepath.Join(renamed, "start.ble")) })
	signals(t, w, "delete a folder", func() error { return os.RemoveAll(filepath.Join(design, "screens")) })
	signals(t, w, "switch branch", func() error { return os.WriteFile(head, []byte("ref: refs/heads/other\n"), 0o600) })
	signals(t, w, "change the project list", func() error { return Save([]Project{p}) })
	if runtime.GOOS == "linux" && w.Polling() {
		t.Fatal("fell back to polling, so the signals above may be the timer's")
	}
	signals(t, w, "remove the project folder", func() error { return os.RemoveAll(p.Path) })
	signals(t, w, "put the project folder back", func() error { return os.MkdirAll(design, 0o700) })
}

func TestWatchPollsAProjectThatIsNotThere(t *testing.T) {
	p := registered(t)
	root := filepath.Join(p.Path, "later")
	w := NewWatch(root)
	defer w.Close()
	if !w.Polling() {
		t.Fatal("not polling a missing folder")
	}
	signals(t, w, "create the folder", func() error { return os.Mkdir(root, 0o700) })
}
