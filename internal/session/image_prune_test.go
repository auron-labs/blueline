package session

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/imagestore"
	"blueline/internal/undostore"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPruneImagesKeepsWhatDesignsUse(t *testing.T) {
	s, dir := storeSession(t)
	urls := make([]string, 0, 4)
	for _, w := range []int{1, 2, 3, 4} {
		url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, w, 1))
		if err != nil {
			t.Fatal(err)
		}
		urls = append(urls, url)
	}
	userFile := filepath.Join(dir, imagestore.Dir, "mine.png")
	if err := os.WriteFile(userFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// urls[0] is used by a design on disk, urls[1] by an open unsaved one.
	if err := os.WriteFile(filepath.Join(dir, "a.ble"), []byte(`{"fill":"`+urls[0]+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneImages(dir, []byte(`{"fill":"`+urls[1]+`"}`)); err != nil {
		t.Fatal(err)
	}
	exists := func(url string) bool {
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(url)))
		return err == nil
	}
	if !exists(urls[0]) || !exists(urls[1]) {
		t.Fatal("pruned an image a design uses")
	}
	if exists(urls[2]) || exists(urls[3]) {
		t.Fatal("kept an image nothing uses")
	}
	if _, err := os.Stat(userFile); err != nil {
		t.Fatal("deleted a file that is not stored by content")
	}
}

func TestPruneImagesWithoutAStoreIsANoOp(t *testing.T) {
	if _, err := PruneImages(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneImages(strings.Repeat("x", 3) + "/missing"); err != nil {
		t.Fatal(err)
	}
}

func TestUndoStoresAPrunedImageAgain(t *testing.T) {
	store, dir := storeSession(t)
	url, _, err := imagestore.Store(store.Doc.Dir(), pngBytes(t, 5, 5))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"shot","type":"frame","width":50,"height":50,"fill":{"type":"image","url":"`+url+`","mode":"cover"}}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	file := filepath.Join(dir, filepath.FromSlash(url))

	if err := s.WS.Delete(doc.Children[0]); err != nil {
		t.Fatal(err)
	}
	open, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	removed, err := PruneImages(dir, open)
	if err != nil {
		t.Fatal(err)
	}
	s.KeepPruned(removed)
	if _, err := os.Stat(file); err == nil {
		t.Fatal("kept an image no design uses")
	}

	if !s.WS.Undo() {
		t.Fatal("undo failed")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("undo restored the layer without its image")
	}
	// Redo then undo again: the image is stored once more, not lost.
	s.WS.Redo()
	removed, err = PruneImages(dir, open)
	if err != nil {
		t.Fatal(err)
	}
	s.KeepPruned(removed)
	s.WS.Undo()
	if _, err := os.Stat(file); err != nil {
		t.Fatal("second undo restored the layer without its image")
	}
}

func TestPruneImagesKeepsWhatSavedUndoHistoryUses(t *testing.T) {
	s, dir := storeSession(t)
	url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 5, 5))
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 6, 6))
	if err != nil {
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
	// The history of a design in the folder, which is not open.
	design := filepath.Join(dir, "Other.ble")
	if err := os.WriteFile(design, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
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
	if err := undostore.Open(undoDir).Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}

	if _, err := PruneImages(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(url))); err != nil {
		t.Fatalf("pruned an image the undo history refers to: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(other))); err == nil {
		t.Fatal("kept an image nothing refers to")
	}
}

func TestPruneImagesIgnoresAnUnreadableUndoIndex(t *testing.T) {
	s, dir := storeSession(t)
	url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 5, 5))
	if err != nil {
		t.Fatal(err)
	}
	design := filepath.Join(dir, "Other.ble")
	if err := os.WriteFile(design, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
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
	if err := os.MkdirAll(undoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(undoDir, "bad.index.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := PruneImages(dir)
	if err != nil || len(removed) != 1 {
		t.Fatalf("PruneImages removed %d, %v; an unreadable index must not stop pruning", len(removed), err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(url))); err == nil {
		t.Fatal("kept an image nothing refers to")
	}
}

func TestPruneImagesWithoutAHistoryFolderStillPrunes(t *testing.T) {
	s, dir := storeSession(t)
	if _, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 5, 5)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	removed, err := PruneImages(dir)
	if err != nil || len(removed) != 1 {
		t.Fatalf("PruneImages removed %d, %v", len(removed), err)
	}
}

func TestImagesAcrossFolders(t *testing.T) {
	s, dir := storeSession(t)
	project := filepath.Join(dir, ".blueline")
	mobile := filepath.Join(project, "mobile")
	s.Doc.SetDir(mobile)
	url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 7, 7))
	if err != nil {
		t.Fatal(err)
	}
	// A design in another folder names the image where it is.
	root := filepath.Join(project, "Home.ble")
	if err := os.WriteFile(root, []byte(`{"fill":"mobile/`+url+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := PruneImages(mobile); err != nil || len(removed) != 0 {
		t.Fatalf("pruned an image another folder uses: %v %v", removed, err)
	}

	// Layers brought from that folder get a copy in the store beside them.
	s.Doc.SetDir(project)
	n := ble.NewNode("shot", "frame", map[string]any{"fill": map[string]any{"type": "image", "url": "mobile/" + url}})
	s.AdoptStoredImages(s.Doc, n)
	fill, _ := n.Get("fill")
	if got := fill.(map[string]any)["url"]; got != url {
		t.Fatalf("fill names %v, want %s", got, url)
	}
	if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(url))); err != nil {
		t.Fatal(err)
	}
}

func TestPruneImagesThroughASymlinkedDesignFolder(t *testing.T) {
	s, dir := storeSession(t)
	target, project := filepath.Join(dir, "designs"), filepath.Join(dir, ".blueline")
	if err := os.MkdirAll(filepath.Join(target, "mobile"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, project); err != nil {
		t.Fatal(err)
	}
	s.Doc.SetDir(project)
	url, _, err := imagestore.Store(s.Doc.Dir(), pngBytes(t, 7, 7))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "mobile", "A.ble"), []byte(`{"fill":"../`+url+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := PruneImages(project); err != nil || len(removed) != 0 {
		t.Fatalf("pruned an image another folder uses: %d %v", len(removed), err)
	}
}
