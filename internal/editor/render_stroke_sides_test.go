package editor

import (
	"image"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

func renderStrokedRect(t *testing.T, props string) *image.RGBA {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"r","type":"rectangle","x":20,"y":20,"width":60,"height":60,`+props+`}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return renderDoc(doc)
}

func inked(img *image.RGBA, x, y int) bool {
	c := img.RGBAAt(x, y)
	return c.A > 128 && c.R < 128
}

func TestPerSideStrokePaintsOnlyThoseSides(t *testing.T) {
	for _, align := range []string{"inner", "center", "outer"} {
		img := renderStrokedRect(t, `"stroke":"#000000","strokeAlignment":"`+align+`","strokeWidth":{"bottom":4,"left":2}`)
		if !inked(img, 50, 79) && !inked(img, 50, 80) {
			t.Errorf("%s: no bottom stroke", align)
		}
		if !inked(img, 20, 50) && !inked(img, 19, 50) {
			t.Errorf("%s: no left stroke", align)
		}
		if inked(img, 50, 21) || inked(img, 78, 50) {
			t.Errorf("%s: top or right side painted", align)
		}
	}
}

func TestPerSideStrokeWidthsDiffer(t *testing.T) {
	img := renderStrokedRect(t, `"stroke":"#000000","strokeAlignment":"inner","strokeWidth":{"bottom":6,"right":2}`)
	thickness := func(x, y, dx, dy int) (n int) {
		for inked(img, x, y) {
			n++
			x, y = x+dx, y+dy
		}
		return n
	}
	if bottom, right := thickness(50, 79, 0, -1), thickness(79, 50, -1, 0); bottom < 5 || right > 3 {
		t.Errorf("bottom %d px and right %d px thick, want about 6 and 2", bottom, right)
	}
}

func TestUniformStrokeStillSurroundsTheShape(t *testing.T) {
	img := renderStrokedRect(t, `"stroke":"#000000","strokeAlignment":"inner","strokeWidth":3`)
	if !inked(img, 50, 21) || !inked(img, 78, 50) || !inked(img, 50, 78) || !inked(img, 21, 50) {
		t.Error("a numeric strokeWidth must stroke all four sides")
	}
}
