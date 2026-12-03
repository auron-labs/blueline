package editor

import (
	"blueline/internal/markup"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReactCopyFallsBackToEveryTopLevelLayer(t *testing.T) {
	s, _ := htmlSession(t)
	s.Sel = nil
	code, err := s.SelectionReact(markup.ModeReact)
	if err != nil || !strings.Contains(code, "export function Board()") {
		t.Fatalf("%v\n%s", err, code)
	}
}

func TestReactExportFiles(t *testing.T) {
	s, _ := htmlSession(t)
	_ = s.SelectByID([]string{"photo"})
	out := filepath.Join(t.TempDir(), "photo.tsx")
	if _, err := s.ExportHTMLAs(out, markup.Options{Mode: markup.ModeReact, Assets: markup.AssetsFiles}); err != nil {
		t.Fatal(err)
	}
	code, _ := os.ReadFile(out)
	if !strings.Contains(string(code), `src="assets/photo.png"`) {
		t.Errorf("image not referenced from assets:\n%s", code)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(out), "assets", "photo.png")); err != nil {
		t.Error(err)
	}
}
