package session

import (
	"blueline/internal/fonts"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdewolff/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestAddFontFileUnpacksWebFonts(t *testing.T) {
	sf, err := font.ParseSFNT(goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	woff2, err := sf.WriteWOFF2()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "Go Web.woff2")
	if err := os.WriteFile(src, woff2, 0o644); err != nil {
		t.Fatal(err)
	}
	s := fontSession(t, "Go")
	family, err := s.AddFontFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if family != "Go" {
		t.Errorf("family %q, want Go", family)
	}
	if !fonts.Available(family) {
		t.Error("the imported web font is not available to text")
	}
	if _, err := s.AddFontFile(filepath.Join(t.TempDir(), "x.eot")); err == nil {
		t.Error("an unsupported font file type was accepted")
	}
}
