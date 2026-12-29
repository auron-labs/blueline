package editor

import (
	"blueline/internal/markup"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

type exporter interface {
	ExportHTMLAs(path string, opts markup.Options) ([]string, error)
	Export(path, format string, scale float64) ([]string, error)
}

// exportMarkup writes the export for opts to a temporary folder and returns
// the files it produced, keyed by their path below it.
func exportMarkup(t *testing.T, s exporter, opts markup.Options) *markup.Result {
	t.Helper()
	dir := t.TempDir()
	main := filepath.Join(dir, "index.html")
	if _, err := s.ExportHTMLAs(main, opts); err != nil {
		t.Fatal(err)
	}
	out := &markup.Result{Files: map[string][]byte{}, Main: "index.html"}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G122: test walk reads files it just listed under t.TempDir()
		if err != nil {
			return fmt.Errorf("read export file: %w", err)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("rel export path: %w", err)
		}
		out.Files[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// exportedPixels is the PNG export of the selection (the whole design when
// nothing is selected) at scale.
func exportedPixels(t *testing.T, s exporter, scale float64) *image.RGBA {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.png")
	if _, err := s.Export(path, "png", scale); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out
}
