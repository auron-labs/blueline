package editor

import (
	"slices"
	"testing"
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
		if !slices.Contains(tt.Menu(), label) {
			t.Errorf("export menu omitted %q: %v", label, tt.Menu())
		}
	}
	tt.CloseMenu()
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
		if err := tt.ChooseMenuItem("Export HTML", step.item); err != nil {
			t.Fatal(err)
		}
		if a.sess.htmlFiles != step.wantSet {
			t.Fatalf("after %q htmlFiles = %v, want %v", step.item, a.sess.htmlFiles, step.wantSet)
		}
	}
}
