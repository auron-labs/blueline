//go:build unix

package session

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/imagestore"
	"blueline/internal/undostore"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A save writes the index of its history before the design's file is
// replaced, so a prune that has read the design's old file must still see the
// index. The design file here is a pipe, which holds the prune's read of it
// until the save has indexed its step.
func TestPruneImagesSeesAnIndexWrittenWhileItReadsDesigns(t *testing.T) {
	s, dir := storeSession(t)
	url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 5, 5))
	if err != nil {
		t.Fatal(err)
	}
	design := filepath.Join(dir, "Busy.ble")
	if err := syscall.Mkfifo(design, 0o600); err != nil {
		t.Fatal(err)
	}
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("shot", "frame", map[string]any{
		"x": 0., "y": 0., "width": 50., "height": 50.,
		"fill": map[string]any{"type": "image", "url": url, "mode": "cover"},
	}))
	ws := ble.NewWorkspace(doc)
	if err := ws.Delete(doc.Find("shot")); err != nil {
		t.Fatal(err)
	}
	hist, err := history.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	undoDir, err := hist.UndoDir(design)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := PruneImages(dir)
		done <- err
	}()
	// The prune is reading designs, or about to: index the step, then let the
	// design's file be read as it was.
	if err := undostore.Open(undoDir).Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(design, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"version":"1","children":[]}`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(url))); err != nil {
		t.Fatalf("pruned an image that a newly indexed step needs: %v", err)
	}
}
