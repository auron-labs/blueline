package session

import (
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
	if err := PruneImages(dir, []byte(`{"fill":"`+urls[1]+`"}`)); err != nil {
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
	if err := PruneImages(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := PruneImages(strings.Repeat("x", 3) + "/missing"); err != nil {
		t.Fatal(err)
	}
}
