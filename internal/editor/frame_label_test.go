package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// runeWidth measures every rune as 6 units.
func runeWidth(s string) float32 { return float32(utf8.RuneCountInString(s)) * 6 }

func TestEllipsizeKeepsLabelsOnOneLineWithinWidth(t *testing.T) {
	name := "Subscriptions/Create — /subscriptions/create"
	if got := ellipsize(name, 1000, runeWidth); got != name {
		t.Fatalf("a label that fits must be unchanged, got %q", got)
	}
	for _, width := range []float32{12, 48, 100, 200} {
		got := ellipsize(name, width, runeWidth)
		if !strings.HasSuffix(got, "…") || strings.Contains(got, "\n") {
			t.Errorf("width %v: %q must be one line ending in an ellipsis", width, got)
		}
		if runeWidth(got) > width && got != "…" {
			t.Errorf("width %v: %q measures %v", width, got, runeWidth(got))
		}
	}
	if got, _ := new(labelFits).natural("a\nb", lookName); got != "a b" {
		t.Errorf("line breaks must collapse, got %q", got)
	}
}

func TestScreensAreNamedOnce(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"comp","type":"frame","reusable":true,"x":-900,"y":0,"width":300,"height":600},
		{"id":"plain","type":"frame","name":"Plain","x":0,"y":0,"width":300,"height":600,"children":[
			{"id":"inner","type":"frame","name":"Inner","width":100,"height":100}]},
		{"id":"inst","type":"ref","ref":"comp","name":"Instance","x":400,"y":0},
		{"id":"titled","type":"ref","ref":"comp","name":"Titled","x":800,"y":0},
		{"id":"t1","type":"text","content":"Titled","x":800,"y":-26,"fontSize":12},
		{"id":"titledframe","type":"frame","name":"Titled frame","x":1200,"y":0,"width":300,"height":600},
		{"id":"t2","type":"text","content":"Titled frame","x":1200,"y":-26,"fontSize":12},
		{"id":"far","type":"frame","name":"Far","x":1600,"y":0,"width":300,"height":600},
		{"id":"t3","type":"text","content":"Far","x":1600,"y":-80,"fontSize":12},
		{"id":"aside","type":"frame","name":"Aside","x":2000,"y":0,"width":300,"height":600},
		{"id":"t4","type":"text","content":"Aside","x":2100,"y":-26,"fontSize":12},
		{"id":"other","type":"frame","name":"Other","x":2400,"y":0,"width":300,"height":600},
		{"id":"t5","type":"text","content":"A note","x":2400,"y":-26,"fontSize":12}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	laid := s.layout()
	for path, want := range map[string]layerLabel{
		"plain":       labelAlways,
		"inst":        labelAlways,
		"titled":      labelNever,
		"titledframe": labelNever,
		"far":         labelAlways,
		"aside":       labelAlways,
		"other":       labelAlways,
		"comp":        labelWhileHovered,
		"plain/inner": labelWhileHovered,
		"t1":          labelWhileHovered,
	} {
		e := laid.ByPath(path)
		if e == nil {
			t.Fatalf("%s: not laid out", path)
		}
		if got := s.labelFor(e); got != want {
			t.Errorf("%s: label %v, want %v", path, got, want)
		}
	}
	// Rewording a title hands the screen's name back to the canvas.
	doc.FindLocal("t1").Set("content", "Reworded")
	s.InvalidateLayout()
	if got := s.labelFor(s.layout().ByPath("titled")); got != labelAlways {
		t.Errorf("after rewording its title: label %v, want %v", got, labelAlways)
	}
}

func TestOpeningADesignFitsItToTheCanvas(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"a","type":"frame","name":"Subscriptions/Create — /subscriptions/create","x":0,"y":0,"width":1280,"height":800,"fill":"#FFFFFF"},
		{"id":"b","type":"frame","x":1400,"y":0,"width":1280,"height":800,"fill":"#FFFFFF"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	a := &editorApp{cv: s}
	draw := func() {
		ui.NewTester(func() {
			ui.Box().Style(style.Width(900), style.Height(600)).Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r, newCanvasInk()) })
		}, 900, 600).Frame()
	}
	draw()
	want := newCanvas(doc)
	want.fitRect(ble.Rect{W: 2680, H: 800}, 900, 600)
	if s.zoom != want.zoom || s.panX != want.panX || s.panY != want.panY {
		t.Fatalf("opened at zoom %v pan (%v,%v), want fitted %v (%v,%v)", s.zoom, s.panX, s.panY, want.zoom, want.panX, want.panY)
	}
	// Later frames leave the user's viewport alone.
	s.zoom, s.panX, s.panY = 1, 10, 10
	draw()
	if s.zoom != 1 || s.panX != 10 {
		t.Fatal("only the first frame fits the content")
	}
}
