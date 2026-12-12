package editor

import (
	"slices"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestExportMenuListsEveryFormat(t *testing.T) {
	_, tt := newChromeTester(t, 960, 620)
	if err := tt.Click("Export…"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{
		"Export token JSON…", "Export PNG", "Export JPEG", "Export WEBP", "Export PDF", "Export SVG",
		"Export HTML", "Export selection as ZIP", "Export selection as PDF", "Export slides as PDF", "Export slides ZIP",
	} {
		if !slices.Contains(tt.Texts(), label) {
			t.Errorf("export menu omitted %q: %v", label, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
}

// The image-handling choice sits in the HTML submenu and opens no dialog, so
// the menu can drive it; the file entries beside it need a native dialog.
func TestExportHTMLImageChoiceTogglesFromTheMenu(t *testing.T) {
	a, tt := newChromeTester(t, 960, 620)
	for _, step := range []struct {
		item    string
		wantSet bool
	}{
		{"Images: embedded in the page", true},
		{"Images: copied to assets/", false},
	} {
		if err := tt.Click("Export…"); err != nil {
			t.Fatal(err)
		}
		r, ok := tt.Find("Export HTML")
		if !ok {
			t.Fatal("export menu has no HTML entry")
		}
		tt.MoveTo(pt(r.X+r.W/2, r.Y+r.H/2))
		if err := tt.Click(step.item); err != nil {
			t.Fatal(err)
		}
		if a.cv.HTMLFiles != step.wantSet {
			t.Fatalf("after %q htmlFiles = %v, want %v", step.item, a.cv.HTMLFiles, step.wantSet)
		}
	}
}
