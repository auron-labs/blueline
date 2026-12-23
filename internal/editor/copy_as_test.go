package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"bytes"
	"image/png"
	"strings"
	"testing"
)

// copyAsSession opens two frames; the first holds a nested text layer.
func copyAsSession(t *testing.T) *session.Session {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"type":"frame","id":"card","layout":"none","x":100,"y":50,"width":200,"height":120,"fill":"#3366FF","children":[
			{"type":"text","id":"label","x":10,"y":20,"content":"SelectedLabel","fontSize":14,"fill":"#FFFFFF"}]},
		{"type":"frame","id":"other","x":400,"y":300,"width":80,"height":80,"fill":"#FF0000","children":[
			{"type":"text","id":"stray","x":5,"y":5,"content":"UnselectedLabel","fontSize":14,"fill":"#000000"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	return s
}

func TestSelectionPNGMatchesSelectionAtScale(t *testing.T) {
	s := copyAsSession(t)
	s.Sel = []string{"card"}
	data, err := s.SelectionPNG(copyScale)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 400 || b.Dy() != 240 {
		t.Fatalf("selection PNG is %dx%d, want 400x240", b.Dx(), b.Dy())
	}

	// Nothing selected falls back to the whole document: 100..480 x 50..380.
	s.Sel = nil
	data, err = s.SelectionPNG(copyScale)
	if err != nil {
		t.Fatal(err)
	}
	img, _ = png.Decode(bytes.NewReader(data))
	if b := img.Bounds(); b.Dx() != 760 || b.Dy() != 660 {
		t.Fatalf("document PNG is %dx%d, want 760x660", b.Dx(), b.Dy())
	}
}

func TestSelectionHTMLHoldsOnlyTheSelection(t *testing.T) {
	s := copyAsSession(t)
	s.Sel = []string{"card"}
	out, err := s.SelectionHTML()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "SelectedLabel") || !strings.Contains(out, "#3366FF") {
		t.Fatalf("selected layer missing:\n%s", out)
	}
	if strings.Contains(out, "UnselectedLabel") || strings.Contains(out, "#FF0000") {
		t.Fatalf("unselected layer exported:\n%s", out)
	}
	// The nested label sits at its own offset inside the selected frame and,
	// having no box width, stays on one line.
	if !strings.Contains(out, "left:10px;top:20px;") || !strings.Contains(out, "white-space:nowrap") {
		t.Fatalf("nested layer not positioned inside its parent:\n%s", out)
	}

	s.Sel = nil
	if out, err = s.SelectionHTML(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "SelectedLabel") || !strings.Contains(out, "UnselectedLabel") {
		t.Fatalf("whole document expected when nothing is selected:\n%s", out)
	}
}
