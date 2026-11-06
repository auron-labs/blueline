package editor

// Seeded views for the multiple-fill, gradient handle and image crop UI.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

const (
	harnessFillsNode = "card"
	harnessCropNode  = "photo"
	harnessPhoto     = "photo.png"
)

// writeHarnessPhoto writes a 320x200 picture with distinct regions, so a crop
// or move of it is easy to see.
func writeHarnessPhoto(dir string) error {
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			c := color.RGBA{R: uint8(40 + x*180/320), G: uint8(60 + y*140/200), B: 200, A: 255}
			if (x/40+y/40)%2 == 0 {
				c = color.RGBA{R: c.R / 2, G: c.G / 2, B: c.B / 2, A: 255}
			}
			if (x-240)*(x-240)+(y-70)*(y-70) < 38*38 {
				c = color.RGBA{R: 255, G: 214, B: 90, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(filepath.Join(dir, harnessPhoto))
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// newHarnessFillEditor opens an editor on a fresh document made by build, in
// the seeded project's folder so the picture beside it resolves.
func newHarnessFillEditor(fixtures string, build func(doc *pen.Document), prepare func(s *session)) (*editorApp, func(), error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Dir(a.nav.documentPath)
	if err := writeHarnessPhoto(dir); err != nil {
		cleanup()
		return nil, nil, err
	}
	doc := pen.NewDocument()
	doc.SetDir(dir)
	build(doc)
	s := newSession(doc)
	s.zoom, s.panX, s.panY = 1.5, 70, 70
	s.refresh()
	prepare(s)
	s.refresh()
	a.sess = s
	return a, cleanup, nil
}

func harnessFillsDocument(doc *pen.Document) {
	doc.AddChild(nil, &pen.Node{ID: harnessFillsNode, Type: "rectangle", Props: map[string]any{
		"name": "Hero card", "x": 40., "y": 40., "width": 360., "height": 220., "cornerRadius": 18.,
		"fill": []any{
			"#2F2A6B",
			map[string]any{
				"type": "gradient", "gradientType": "linear", "rotation": 225., "size": map[string]any{"width": 1., "height": 0.8},
				"colors": []any{
					map[string]any{"color": "#FF8A5B", "position": 0.},
					map[string]any{"color": "#E5446D", "position": 0.55},
					map[string]any{"color": "#E5446D00", "position": 1.},
				},
			},
			map[string]any{"type": "image", "url": "./" + harnessPhoto, "mode": "cover", "opacity": 0.25},
		},
	}})
}

func harnessCropDocument(doc *pen.Document) {
	doc.AddChild(nil, &pen.Node{ID: harnessCropNode, Type: "rectangle", Props: map[string]any{
		"name": "Photo", "x": 40., "y": 40., "width": 300., "height": 200., "cornerRadius": 12.,
		"fill": map[string]any{"type": "image", "url": "./" + harnessPhoto, "mode": "cover"},
	}})
}

func focusHarnessFill(s *session, id string, index int) {
	s.sel = []string{id}
	s.fillFocusFor(s.byPath[id])
	s.fillFocus.index = index
}

// harnessDragFrom presses at a screen point, drags to another and drops.
func harnessDragFrom(s *session, from, to P) {
	s.press(from, ui.InputEvent{})
	s.dragMove(P{from.X + 2, from.Y}, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
	s.refresh()
}

func harnessMoveGradientEnd(s *session) {
	handles, _ := s.gradientHandles()
	for _, h := range handles {
		if h.Kind == pen.HandleEnd {
			harnessDragFrom(s, h.at, P{h.at.X - 150, h.at.Y - 60})
			return
		}
	}
}

func harnessMoveCroppedImage(s *session) {
	e := s.byPath[harnessCropNode]
	frame, _ := s.fillFrameOf(e)
	paint := pen.FillList(e.Node.Props["fill"])[0].(map[string]any)
	rect, _ := s.imageRect(e, paint, frame.box)
	corner := frame.screen(pen.Pt{X: rect.X + rect.W, Y: rect.Y + rect.H})
	harnessDragFrom(s, corner, P{corner.X + 90, corner.Y + 60})
	middle := frame.screen(pen.Pt{X: frame.box.W / 2, Y: frame.box.H / 2})
	harnessDragFrom(s, middle, P{middle.X - 120, middle.Y - 40})
}

// HarnessFills builds the editor on a layer with three fills, the gradient
// chosen so its handles show on the canvas.
func HarnessFills(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFillsDocument, func(s *session) { focusHarnessFill(s, harnessFillsNode, 1) })
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}

// HarnessFillsDragged is HarnessFills after dragging the gradient's end handle.
func HarnessFillsDragged(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFillsDocument, func(s *session) {
		focusHarnessFill(s, harnessFillsNode, 1)
		harnessMoveGradientEnd(s)
	})
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}

// HarnessImageCrop builds the editor with an image fill in crop mode.
func HarnessImageCrop(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessCropDocument, func(s *session) {
		focusHarnessFill(s, harnessCropNode, 0)
		s.fillFocus.crop = true
	})
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}

// HarnessImageCropDragged is HarnessImageCrop after scaling and moving the image.
func HarnessImageCropDragged(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessCropDocument, func(s *session) {
		focusHarnessFill(s, harnessCropNode, 0)
		s.fillFocus.crop = true
		harnessMoveCroppedImage(s)
	})
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}
