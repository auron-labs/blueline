package session

import (
	"blueline/internal/ble"
	"bytes"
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

func storeSession(t *testing.T) (*Session, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(doc), dir
}

func TestStoredImagesAreAddressedByContent(t *testing.T) {
	s, dir := storeSession(t)
	data := pngBytes(t, 20, 10)
	url, cfg, err := s.StoreImage(data)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 20 || cfg.Height != 10 {
		t.Fatalf("size %dx%d", cfg.Width, cfg.Height)
	}
	again, _, err := s.StoreImage(data)
	if err != nil || again != url {
		t.Fatalf("same bytes stored as %q then %q (%v)", url, again, err)
	}
	other, _, err := s.StoreImage(pngBytes(t, 21, 10))
	if err != nil || other == url {
		t.Fatalf("different bytes share %q", url)
	}
	if !strings.HasPrefix(url, "assets/") || !strings.HasSuffix(url, ".png") {
		t.Fatalf("url %q", url)
	}
	path, err := s.Doc.ResolveURI(url)
	if err != nil || path != filepath.Join(dir, url) {
		t.Fatalf("resolves to %q (%v)", path, err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("stored bytes differ (%v)", err)
	}
}

func TestStoreImageRejectsNonImages(t *testing.T) {
	s, dir := storeSession(t)
	if _, _, err := s.StoreImage([]byte("not an image")); err == nil {
		t.Fatal("stored text as an image")
	}
	if _, err := os.Stat(filepath.Join(dir, imageStoreDir)); err == nil {
		t.Fatal("created the store for nothing")
	}
}

func TestScreenshotsLandInTheStore(t *testing.T) {
	s, dir := storeSession(t)
	node, err := s.AddScreenshot(pngBytes(t, 8, 8), 8, 8, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	fills, _ := node.Value("fill").([]any)
	url, _ := fills[0].(map[string]any)["url"].(string)
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(url))); err != nil || !strings.HasPrefix(url, "assets/") {
		t.Fatalf("screenshot url %q: %v", url, err)
	}
}

func TestStoreImageAcceptsEveryImportableFormat(t *testing.T) {
	s, _ := storeSession(t)
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	url, cfg, err := s.StoreImage(buf.Bytes())
	if err != nil || !strings.HasSuffix(url, ".bmp") || cfg.Width != 3 {
		t.Fatalf("bmp stored as %q, %dx%d (%v)", url, cfg.Width, cfg.Height, err)
	}
}
