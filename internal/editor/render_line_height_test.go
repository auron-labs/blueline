package editor

import (
	"image"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

// inkSpan returns the first and last rows holding ink.
func inkSpan(img *image.RGBA) (first, last int) {
	first, last = -1, -1
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if c := img.RGBAAt(x, y); c.A > 128 && c.R < 128 {
				if first < 0 {
					first = y
				}
				last = y
				break
			}
		}
	}
	return first, last
}

func renderText(t *testing.T, props string) *image.RGBA {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"t","type":"text","x":0,"y":0,"width":100,"height":100,"fontSize":20,"fill":"#000000","textGrowth":"fixed-width-height",`+props+`}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return renderDoc(doc)
}

func TestLineHeightCentresGlyphsInTheLineBox(t *testing.T) {
	tight, _ := inkSpan(renderText(t, `"content":"H","lineHeight":1`))
	loose, _ := inkSpan(renderText(t, `"content":"H","lineHeight":3`))
	// A 3x line box is 40px taller than a 1x one; the glyph sits in its middle.
	if shift := loose - tight; shift < 17 || shift > 23 {
		t.Errorf("glyph moved %d px, want about 20", shift)
	}
}

func TestLineHeightSetsLinePitch(t *testing.T) {
	one, _ := inkSpan(renderText(t, `"content":"H\nH","lineHeight":2`))
	_, last := inkSpan(renderText(t, `"content":"H\nH","lineHeight":2`))
	_, lastSingle := inkSpan(renderText(t, `"content":"H","lineHeight":2`))
	if pitch := last - lastSingle; pitch < 38 || pitch > 42 {
		t.Errorf("second line %d px below the first (first ink at %d), want 40", pitch, one)
	}
}

func TestLineHeightMiddleAlignUsesTheLineBoxHeight(t *testing.T) {
	first, last := inkSpan(renderText(t, `"content":"H","lineHeight":3,"textAlignVertical":"middle"`))
	if mid := (first + last) / 2; mid < 47 || mid > 53 {
		t.Errorf("glyph centred at %d, want about 50", mid)
	}
}
