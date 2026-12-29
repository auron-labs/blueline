package editor

import (
	"blueline/internal/ble"
	"path/filepath"
	"strings"
	"testing"
)

// A report naming several things the SVG leaves out can be read whole, and
// goes once an export loses nothing.
func TestSVGExportNoticeIsReadableAndGoesAfterACompleteExport(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"card","type":"rectangle","x":0,"y":0,"width":80,"height":60,"fill":"#FF8800","effect":[{"type":"noise"},{"type":"background_blur","radius":8}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &stubDocument{}, cv: newCanvas(doc)}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	export := func(format string) {
		t.Helper()
		if err := a.cv.exportDesign(filepath.Join(t.TempDir(), "out"), format, 1); err != nil {
			t.Fatal(err)
		}
		changed()
		settle(tt)
	}

	export("SVG")
	notice := a.cv.Status
	text, ok := tt.Find(notice)
	if !ok || !strings.Contains(notice, "noise") || !strings.Contains(notice, "; ") {
		t.Fatalf("notice %q is not shown", notice)
	}
	dismiss, ok := tt.Find("Dismiss message")
	if !ok || text.H < 30 || text.W > 480 || dismiss.Y > text.Y || dismiss.X < text.X+text.W {
		t.Errorf("long notice: text %v, dismiss button %v", text, dismiss)
	}

	export("PNG")
	if a.cv.Status != "" {
		t.Errorf("after a complete export the notice is still %q", a.cv.Status)
	}

	// A name with nowhere to break, in the narrowest window.
	tt.Resize(960, 700)
	a.cv.Status = "Missing files: " + strings.Repeat("0123456789abcdef", 4) + ".png"
	settle(tt)
	if err := tt.Click("Dismiss message"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Status != "" {
		t.Errorf("the notice %q cannot be dismissed in a narrow window", a.cv.Status)
	}
	a.cv.Status = "Select one layer to compare"
	export("PNG")
	if a.cv.Status != "Select one layer to compare" {
		t.Errorf("an export took another message down: %q", a.cv.Status)
	}
}
