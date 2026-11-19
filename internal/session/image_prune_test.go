package session

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPruneImagesKeepsWhatDesignsUse(t *testing.T) {
	s, dir := storeSession(t)
	var urls []string
	for _, w := range []int{1, 2, 3, 4} {
		url, _, err := s.StoreImage(pngBytes(t, w, 1))
		if err != nil {
			t.Fatal(err)
		}
		urls = append(urls, url)
	}
	userFile := filepath.Join(dir, imageStoreDir, "mine.png")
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
	url, _, err := store.StoreImage(pngBytes(t, 5, 5))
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
