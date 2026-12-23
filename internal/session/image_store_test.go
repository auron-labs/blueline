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
