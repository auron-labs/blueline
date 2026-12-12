package editor

import (
	"image"
	"image/color"
	"testing"
)

func pixelNear(t *testing.T, img *image.RGBA, x, y int, want [3]uint8, what string) {
	t.Helper()
	got := img.RGBAAt(x, y)
	for i, w := range want {
		g := [3]uint8{got.R, got.G, got.B}[i]
		if d := int(g) - int(w); d < -2 || d > 2 {
			t.Errorf("%s at (%d,%d): got %v, want about %v", what, x, y, color.RGBA{got.R, got.G, got.B, got.A}, want)
			return
		}
	}
}

func blendedFill(mode string) string {
	return `{"type":"color","color":"#4080C0","blendMode":"` + mode + `"}`
}

func renderOnBackdrop(t *testing.T, fill string, scale float64) *image.RGBA {
	t.Helper()
	return effectsRender(t, `{"id":"base","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#C08040"},{"id":"sq","type":"rectangle","x":20,"y":20,"width":60,"height":60,"fill":`+fill+`}`, scale)
}

func TestBlendModesCompositeTheFillWithTheBackdrop(t *testing.T) {
	// Backdrop (0.75, 0.5, 0.25), source (0.25, 0.5, 0.75).
	cases := []struct {
		mode string
		want [3]uint8
	}{
		{"multiply", [3]uint8{48, 64, 48}},
		{"screen", [3]uint8{207, 191, 207}},
		{"overlay", [3]uint8{159, 128, 96}},
		{"difference", [3]uint8{128, 0, 128}},
		{"color", [3]uint8{88, 152, 215}},
		{"hardLight", [3]uint8{96, 128, 161}},
		{"softLight", [3]uint8{168, 128, 96}},
		{"exclusion", [3]uint8{160, 127, 160}},
		{"luminosity", [3]uint8{168, 104, 40}},
		{"normal", [3]uint8{64, 128, 192}},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			img := renderOnBackdrop(t, blendedFill(c.mode), 1)
			pixelNear(t, img, 50, 50, c.want, "inside the fill")
			pixelNear(t, img, 10, 10, [3]uint8{192, 128, 64}, "outside the fill")
		})
	}
}

func TestNormalBlendModeRendersLikeNoBlendMode(t *testing.T) {
	plain := renderOnBackdrop(t, `{"type":"color","color":"#4080C0"}`, 2)
	normal := renderOnBackdrop(t, blendedFill("normal"), 2)
	if string(plain.Pix) != string(normal.Pix) {
		t.Error("a normal blend mode changed the rendering")
	}
}

func TestBlendedFillScalesAndKeepsItsShape(t *testing.T) {
	img := renderOnBackdrop(t, blendedFill("multiply"), 2)
	pixelNear(t, img, 100, 100, [3]uint8{48, 64, 48}, "inside at 2x")
	pixelNear(t, img, 30, 100, [3]uint8{192, 128, 64}, "outside at 2x")
	pixelNear(t, img, 150, 100, [3]uint8{48, 64, 48}, "inside near the edge at 2x")
}

func TestBlendedFillAlphaWeighsTheBlend(t *testing.T) {
	img := renderOnBackdrop(t, `{"type":"color","color":"#4080C080","blendMode":"multiply"}`, 1)
	pixelNear(t, img, 50, 50, [3]uint8{119, 96, 56}, "half transparent multiply")
}

func TestStackedBlendedFillsBlendWithEachOtherInOrder(t *testing.T) {
	// Red screened with green is yellow; multiplied by grey it halves.
	img := renderOnBackdrop(t, `[{"type":"color","color":"#FF0000"},{"type":"color","color":"#00FF00","blendMode":"screen"},{"type":"color","color":"#808080","blendMode":"multiply"}]`, 1)
	pixelNear(t, img, 50, 50, [3]uint8{128, 128, 0}, "screen then multiply")
	// The same fills in another order blend differently.
	img = renderOnBackdrop(t, `[{"type":"color","color":"#FF0000"},{"type":"color","color":"#808080","blendMode":"multiply"},{"type":"color","color":"#00FF00","blendMode":"screen"}]`, 1)
	pixelNear(t, img, 50, 50, [3]uint8{128, 255, 0}, "multiply then screen")
}

func TestBlendedStrokeBlendsWithTheBackdrop(t *testing.T) {
	img := effectsRender(t, `{"id":"base","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#C08040"},{"id":"sq","type":"rectangle","x":20,"y":20,"width":60,"height":60,"strokeWidth":10,"strokeAlignment":"inside","stroke":{"type":"color","color":"#4080C0","blendMode":"multiply"}}`, 1)
	pixelNear(t, img, 24, 50, [3]uint8{48, 64, 48}, "on the stroke")
	pixelNear(t, img, 50, 50, [3]uint8{192, 128, 64}, "inside the stroke")
}

func TestFillBlendModeIsChosenInTheInspectorAsOneUndoStep(t *testing.T) {
	s := fillsSession(t)
	tt := inspect(s, "box")
	if err := tt.Click("Select fill 1, #FF0000"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Blend mode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Soft light"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := fillJSON(t, s, "box"); got != `{"blendMode":"softLight","color":"#FF0000","type":"color"}` || s.WS.UndoDepth() != 1 {
		t.Fatalf("after choosing Soft light: %s, undo %d", got, s.WS.UndoDepth())
	}
	if err := tt.Click("Blend mode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Normal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := fillJSON(t, s, "box"); got != `{"color":"#FF0000","type":"color"}` || s.WS.UndoDepth() != 2 {
		t.Fatalf("after choosing Normal: %s, undo %d", got, s.WS.UndoDepth())
	}
}

func TestBlendedTextFillBlendsWithTheTextsEarlierFills(t *testing.T) {
	img := exportText(t, `[{"type":"color","color":"#FF0000"},{"type":"color","color":"#00FF00","blendMode":"screen"}]`, 1)
	yellow, other := 0, 0
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			c := img.RGBAAt(x, y)
			switch {
			case c.A == 255 && c.R == 255 && c.G == 255 && c.B == 0:
				yellow++
			case c.A == 255:
				other++
			}
		}
	}
	if yellow == 0 || other > yellow/10 {
		t.Errorf("glyph ink: %d yellow, %d of other colours", yellow, other)
	}
}
