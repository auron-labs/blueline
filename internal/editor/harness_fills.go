//go:build harness

package editor

// Seeded views for the multiple-fill, gradient handle and image crop UI.

import (
	"blueline/internal/ble"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo/ui"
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
	for y := range 200 {
		for x := range 320 {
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
	f, err := os.Create(filepath.Join(dir, harnessPhoto)) //nolint:gosec // G304: writes into the harness temp dir
	if err != nil {
		return fmt.Errorf("create harness photo: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		return fmt.Errorf("encode harness photo: %w", err)
	}
	return nil
}

// newHarnessFillEditor opens an editor on a fresh document made by build, in
// the seeded project's folder so the picture beside it resolves.
func newHarnessFillEditor(fixtures string, build func(doc *ble.Document), prepare func(cv *canvas)) (*editorApp, func(), error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Dir(a.nav.documentPath)
	if err := writeHarnessPhoto(dir); err != nil {
		cleanup()
		return nil, nil, err
	}
	doc := ble.NewDocument()
	doc.SetDir(dir)
	build(doc)
	cv := a.cv.sh.newCanvas(doc)
	cv.zoom, cv.panX, cv.panY = 1.5, 70, 70
	prepare(cv)
	cv.InvalidateLayout()
	a.cv = cv
	return a, cleanup, nil
}

func harnessFillsDocument(doc *ble.Document) {
	doc.AddChild(nil, ble.NewNode(harnessFillsNode, "rectangle", map[string]any{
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
	}))
}

func harnessCropDocument(doc *ble.Document) {
	doc.AddChild(nil, ble.NewNode(harnessCropNode, "rectangle", map[string]any{
		"name": "Photo", "x": 40., "y": 40., "width": 300., "height": 200., "cornerRadius": 12.,
		"fill": map[string]any{"type": "image", "url": "./" + harnessPhoto, "mode": "cover"},
	}))
}

func focusHarnessFill(cv *canvas, id string, index int) {
	cv.Sel = []string{id}
	cv.fillFocusFor(cv.FindPath(id))
	cv.fillFocus.index = index
}

func harnessDragFrom(cv *canvas, from, to ble.Point) {
	cv.press(from, ui.InputEvent{})
	cv.dragMove(ble.Point{X: from.X + 2, Y: from.Y}, ui.InputEvent{})
	cv.dragMove(to, ui.InputEvent{})
	cv.drop(to, ui.InputEvent{})
}

func harnessMoveGradientEnd(cv *canvas) {
	handles, _ := cv.gradientHandles()
	for _, h := range handles {
		if h.Kind == ble.HandleEnd {
			harnessDragFrom(cv, h.at, ble.Point{X: h.at.X - 150, Y: h.at.Y - 60})
			return
		}
	}
}

func harnessMoveCroppedImage(cv *canvas) {
	e := cv.FindPath(harnessCropNode)
	frame, _ := cv.fillFrameOf(e)
	paint := ble.FillList(e.Node.Value("fill"))[0].(map[string]any)
	rect, _, _ := cv.imageRect(e, paint, frame.box)
	corner := frame.screen(ble.Point{X: rect.X + rect.W, Y: rect.Y + rect.H})
	harnessDragFrom(cv, corner, ble.Point{X: corner.X + 90, Y: corner.Y + 60})
	middle := frame.screen(ble.Point{X: frame.box.W / 2, Y: frame.box.H / 2})
	harnessDragFrom(cv, middle, ble.Point{X: middle.X - 120, Y: middle.Y - 40})
}

// harnessFills builds the editor on a layer with three fills, the gradient
// chosen so its handles show on the canvas.
func harnessFills(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFillsDocument, func(cv *canvas) { focusHarnessFill(cv, harnessFillsNode, 1) })
	if err != nil {
		return nil, nil, err
	}
	a.paint = paintTarget{path: harnessFillsNode, property: "fill"}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// harnessFillsDragged builds the fills fixture with a gradient end already
// dragged.
func harnessFillsDragged(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFillsDocument, func(cv *canvas) {
		focusHarnessFill(cv, harnessFillsNode, 1)
		harnessMoveGradientEnd(cv)
	})
	if err != nil {
		return nil, nil, err
	}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// harnessImageCrop builds the crop fixture with cropping enabled on the
// image and the image's choices showing.
func harnessImageCrop(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessCropDocument, func(cv *canvas) {
		focusHarnessFill(cv, harnessCropNode, 0)
		cv.crop.on = true
	})
	if err != nil {
		return nil, nil, err
	}
	a.paint = paintTarget{path: harnessCropNode, property: "fill"}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// harnessImageCropDragged builds the crop fixture with cropping enabled and
// the image already moved.
func harnessImageCropDragged(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessCropDocument, func(cv *canvas) {
		focusHarnessFill(cv, harnessCropNode, 0)
		cv.crop.on = true
		harnessMoveCroppedImage(cv)
	})
	if err != nil {
		return nil, nil, err
	}
	a.paint = paintTarget{path: harnessCropNode, property: "fill"}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}
