package editor

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"penpoc/internal/pen"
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
	if got := ellipsize("a\nb", 1000, runeWidth); got != "a b" {
		t.Errorf("line breaks must collapse, got %q", got)
	}
}

func TestOpeningADesignFitsItToTheCanvas(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
		{"id":"a","type":"frame","name":"Subscriptions/Create — /subscriptions/create","x":0,"y":0,"width":1280,"height":800,"fill":"#FFFFFF"},
		{"id":"b","type":"frame","x":1400,"y":0,"width":1280,"height":800,"fill":"#FFFFFF"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	a := &editorApp{sess: s}
	draw := func() {
		ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Width(900).Height(600).Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r) })
		}, 900, 600).Frame()
	}
	draw()
	want := newSession(doc)
	want.refresh()
	want.fitRect(pen.Rect{W: 2680, H: 800}, 900, 600)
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
