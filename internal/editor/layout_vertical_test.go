package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"math"
	"strings"
	"testing"
)

func TestVerticalFlowKeepsWidthAndHeight(t *testing.T) {
	d := parseFixture(t, "layout-flex.ble")
	laid := d.Layout(ble.EstimateMeasurer{})
	want := map[string]ble.Rect{
		"h1": {X: 8, Y: 148, W: 80, H: 20},
		"h2": {X: 8, Y: 172, W: 40, H: 30},
	}
	for _, node := range laid.Paths() {
		box := laid.Boxes.At(node)
		if expected, ok := want[node.Node.ID]; ok {
			if box != expected {
				t.Fatalf("vertical child %s: %+v, want %+v", node.Node.ID, box, expected)
			}
			delete(want, node.Node.ID)
		}
	}
	if len(want) != 0 {
		t.Fatal("vertical children missing", want)
	}
	s := session.New(parseFixture(t, "romlin.ble"))
	e := s.FindPath("screen/play-card/nested-button")
	if e == nil || s.Layout().Boxes.At(e).W != 144 || s.Layout().Boxes.At(e).H != 44 {
		t.Fatal("nested Button dimensions were swapped")
	}
}

func TestWrappedTextUsesResolvedLayoutWidth(t *testing.T) {
	d := parseFixture(t, "nested-frame.ble")
	laid := d.Layout(ble.EstimateMeasurer{})
	var title, cta ble.Rect
	for _, e := range laid.Paths() {
		box := laid.Boxes.At(e)
		if e.Node.ID == "title" {
			title = box
		}
		if e.Node.ID == "cta" {
			cta = box
		}
	}
	if title.W != 312 || math.Abs(title.H-57.6) > .01 || math.Abs(cta.Y-title.Y-title.H-12) > .01 {
		t.Fatalf("wrapped title/CTA: title=%+v cta=%+v", title, cta)
	}
	for name, document := range map[string]string{
		"absolute":        `{"version":"1","children":[{"id":"parent","type":"frame","layout":"none","width":120,"height":200,"padding":10,"children":[{"id":"text","type":"text","textGrowth":"fixed-width","fontSize":20,"width":"fill_container","content":"abcdefghijklmnopqrst"}]}]}`,
		"horizontal fill": `{"version":"1","children":[{"id":"parent","type":"frame","layout":"horizontal","width":200,"height":200,"gap":20,"children":[{"id":"spacer","type":"rectangle","width":80,"height":10},{"id":"text","type":"text","textGrowth":"fixed-width","fontSize":20,"width":"fill_container","content":"abcdefghijklmnopqrst"}]}]}`,
		"top level":       `{"version":"1","children":[{"id":"text","type":"text","textGrowth":"fixed-width","fontSize":20,"width":100,"content":"abcdefghijklmnopqrst"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			d, err := ble.Parse(strings.NewReader(document), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, height := range []any{nil, 19., "fill_container"} {
				d.FindLocal("text").Set("height", height)
				laid := d.Layout(ble.EstimateMeasurer{})
				for _, e := range laid.Paths() {
					box := laid.Boxes.At(e)
					if e.Node.ID != "text" {
						continue
					}
					want := 72.
					if height == 19. {
						want = 19
					} else if height == "fill_container" && name != "top level" {
						want = 200
						if name == "absolute" {
							want = 180
						}
					}
					if box.W != 100 || box.H != want {
						t.Fatalf("height=%v: %+v, want width100 height%v", height, box, want)
					}
				}
			}
		})
	}
}
