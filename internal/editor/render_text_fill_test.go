package editor

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

// exportText exports a document holding one 400x120 text layer with the
// given fill, at the given scale.
func exportText(t *testing.T, fill string, scale float64) *image.RGBA {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	src := `{"version":"2.22","children":[{"id":"t","type":"text","x":0,"y":0,"width":400,"height":120,
	 "content":"MMMM","fontFamily":"Inter","fontSize":110,"fontWeight":"900","fill":` + fill + `}]}`
	doc, err := pen.Parse(strings.NewReader(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	path := filepath.Join(t.TempDir(), "out.png")
	if err := s.ExportImage(path, scale); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(img.Bounds())
	for y := out.Bounds().Min.Y; y < out.Bounds().Max.Y; y++ {
		for x := out.Bounds().Min.X; x < out.Bounds().Max.X; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

// inkRow returns the opaque pixels of one row, left to right.
func inkRow(img *image.RGBA, y int) (xs []int) {
	for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
		if img.RGBAAt(x, y).A == 255 {
			xs = append(xs, x)
		}
	}
	return xs
}

const redToBlue = `{"type":"gradient","gradientType":"linear","rotation":270,"colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}`

func TestGradientTextFillVariesAcrossTheGlyphsOnly(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		img := exportText(t, redToBlue, scale)
		xs := inkRow(img, int(60*scale))
		if len(xs) < 20 {
			t.Fatalf("scale %v: only %d glyph pixels on the middle row", scale, len(xs))
		}
		first, last := img.RGBAAt(xs[0], int(60*scale)), img.RGBAAt(xs[len(xs)-1], int(60*scale))
		if first.R <= last.R || first.B >= last.B {
			t.Errorf("scale %v: left glyph %v and right glyph %v do not run from red to blue", scale, first, last)
		}
		// Outside the glyphs the layer stays transparent: the bottom right corner holds none.
		if a := img.RGBAAt(img.Bounds().Max.X-1, img.Bounds().Max.Y-1).A; a != 0 {
			t.Errorf("scale %v: corner alpha = %d, want 0", scale, a)
		}
		// Glyphs do not fill their box, so gaps between them are transparent.
		if len(xs) == int(400*scale) {
			t.Errorf("scale %v: the gradient covers the whole row instead of the glyphs", scale)
		}
	}
}

func TestStackedTextFillsPaintInOrder(t *testing.T) {
	over := `[{"type":"color","color":"#00FF00"},{"type":"color","color":"#0000FF","enabled":false},` + redToBlue + `]`
	img := exportText(t, over, 1)
	xs := inkRow(img, 60)
	if len(xs) == 0 {
		t.Fatal("no glyph pixels")
	}
	// The opaque gradient on top hides the green below it.
	if c := img.RGBAAt(xs[0], 60); c.G > 40 {
		t.Errorf("leftmost glyph pixel = %v, want the gradient over the green", c)
	}
}

func TestDisabledGradientTextFallsBackToTheSolidFill(t *testing.T) {
	disabled := strings.Replace(redToBlue, `"type":"gradient"`, `"enabled":false,"type":"gradient"`, 1)
	img := exportText(t, `[{"type":"color","color":"#00FF00"},`+disabled+`]`, 1)
	xs := inkRow(img, 60)
	if len(xs) == 0 {
		t.Fatal("no glyph pixels")
	}
	for _, x := range []int{xs[0], xs[len(xs)/2], xs[len(xs)-1]} {
		if c := img.RGBAAt(x, 60); c.G < 215 || c.R > 40 || c.B > 40 {
			t.Errorf("glyph pixel at %d = %v, want solid green", x, c)
		}
	}
}

func TestHTMLGradientAndMeshTextClipToGlyphs(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	src := `{"version":"2.22","children":[
	 {"id":"g","type":"text","x":0,"y":0,"content":"Gradient","fontSize":40,"fill":` + redToBlue + `},
	 {"id":"m","type":"text","x":0,"y":60,"content":"Mesh","fontSize":40,"fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["#FF0000","#00FF00","#0000FF","#FFFF00"]}},
	 {"id":"s","type":"text","x":0,"y":120,"content":"Solid","fontSize":40,"fill":"#123456"}]}`
	doc, err := pen.Parse(strings.NewReader(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	for _, mode := range []string{htmlPlain, htmlTailwind} {
		out, err := s.buildHTML(htmlOptions{Mode: mode})
		if err != nil {
			t.Fatal(err)
		}
		html := string(out.Files[indexFile])
		if n := strings.Count(html, "background-clip"); n != 2 {
			t.Errorf("mode %v: %d layers clip their background to the text, want the gradient and the mesh", mode, n)
		}
		if !strings.Contains(html, "data:image/png;base64,") {
			t.Errorf("mode %v: the mesh grid is not embedded", mode)
		}
	}
}

func TestTextLayersEditTheirFillsAsAList(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	src := `{"version":"2.22","children":[{"id":"t","type":"text","x":0,"y":0,"width":200,"height":100,"content":"Hi","fontSize":40,"fill":"#FF0000"}]}`
	doc, err := pen.Parse(strings.NewReader(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	tt := inspect(s, "t")
	tt.Click("Add fill")
	if got := fillJSON(t, s, "t"); got != `["#FF0000","#D9D9D9"]` {
		t.Fatalf("fill after Add fill = %s", got)
	}
	s.setFill(s.byPath["t"], "Gradient", map[string]any{"type": "gradient", "gradientType": "linear", "rotation": 270.0,
		"colors": []any{map[string]any{"color": "#FF0000", "position": 0.0}, map[string]any{"color": "#0000FF", "position": 1.0}}})
	s.refresh()
	s.sel = []string{"t"}
	s.fillFocusFor(s.byPath["t"])
	if handles, ok := s.gradientHandles(); !ok || len(handles) < 2 {
		t.Errorf("a gradient text fill has %d handles, want its start, end and stops", len(handles))
	}
}
