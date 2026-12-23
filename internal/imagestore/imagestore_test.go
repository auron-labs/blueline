package imagestore

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStoredImagesAreAddressedByContent(t *testing.T) {
	dir := t.TempDir()
	data := pngBytes(t, 20, 10)
	url, cfg, err := Store(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 20 || cfg.Height != 10 {
		t.Fatalf("size %dx%d", cfg.Width, cfg.Height)
	}
	again, _, err := Store(dir, data)
	if err != nil || again != url {
		t.Fatalf("same bytes stored as %q then %q (%v)", url, again, err)
	}
	other, _, err := Store(dir, pngBytes(t, 21, 10))
	if err != nil || other == url {
		t.Fatalf("different bytes share %q", url)
	}
	if !IsURL(url) || !strings.HasSuffix(url, ".png") {
		t.Fatalf("url %q", url)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(url))); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("stored bytes differ (%v)", err)
	}
}

func TestStoreRejectsNonImages(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Store(dir, []byte("not an image")); !errors.Is(err, ErrNotImage) {
		t.Fatalf("err = %v, want ErrNotImage", err)
	}
	if _, err := os.Stat(filepath.Join(dir, Dir)); err == nil {
		t.Fatal("created the store for nothing")
	}
	if _, _, err := Store("", pngBytes(t, 1, 1)); err == nil {
		t.Fatal("stored an image for a design with no folder")
	}
}

func TestStoreAcceptsEveryImportableFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	url, cfg, err := Store(t.TempDir(), buf.Bytes())
	if err != nil || !strings.HasSuffix(url, ".bmp") || cfg.Width != 3 {
		t.Fatalf("bmp stored as %q, %dx%d (%v)", url, cfg.Width, cfg.Height, err)
	}
}
