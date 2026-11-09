package editor

// browser_shot.go captures the browser pane's page as an image. The web view
// can only photograph what it shows, so a full page or an element larger than
// the view is photographed in pieces, scrolling between them, and joined.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"time"

	"penpoc/internal/pen"
)

//go:embed page_shot.js
var pageShotJS string

const (
	shotTimeout = 60 * time.Second
	// maxShotSide bounds a captured region in page pixels, so a page
	// that scrolls without end cannot exhaust memory.
	maxShotSide = 16000
)

// shotScope is what a capture covers.
type shotScope int

const (
	shotVisible shotScope = iota // what the view shows now
	shotPage                     // the whole page, scrolled through
	shotElement                  // one element, scrolled through
)

// pageShot is a captured image and its size in page pixels.
type pageShot struct {
	PNG           []byte
	Width, Height float64
}

// shotRegion is an area of the page in document pixels.
type shotRegion struct{ X, Y, W, H float64 }

// shotMeasure is what the page reports before a capture.
type shotMeasure struct {
	IW, IH, VW, VH float64 // window size, and the part of it the content fills
	Region         shotRegion
}

// capturePage photographs the page, or the element rootExpr evaluates to.
// grab returns a PNG of what the view shows. It blocks, so callers keep it
// off the UI thread.
func capturePage(ctx context.Context, page pageScripts, grab func() ([]byte, error), scope shotScope, rootExpr string) (pageShot, error) {
	ctx, cancel := context.WithTimeout(ctx, shotTimeout)
	defer cancel()
	run := func(args string) (string, error) {
		raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s)", pageShotJS, args))
		if err != nil {
			return "", err
		}
		text, _ := raw.(string)
		return text, nil
	}
	root := "null"
	if scope != shotVisible {
		root = rootExpr
	}
	text, err := run(fmt.Sprintf("'measure', %s, %t", root, scope == shotPage))
	if err != nil {
		return pageShot{}, err
	}
	var m shotMeasure
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return pageShot{}, errors.New("the page returned nothing")
	}
	if m.Region.W > maxShotSide || m.Region.H > maxShotSide {
		return pageShot{}, fmt.Errorf("the area is %.0f x %.0f pixels, too large to capture; choose a smaller element", m.Region.W, m.Region.H)
	}
	if scope == shotVisible {
		data, err := grab()
		if err != nil {
			return pageShot{}, fmt.Errorf("capture failed: %w", err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return pageShot{}, fmt.Errorf("capture failed: %w", err)
		}
		ratio, err := shotRatio(img, m)
		if err != nil {
			return pageShot{}, err
		}
		b := img.Bounds()
		return pageShot{PNG: data, Width: float64(b.Dx()) / ratio, Height: float64(b.Dy()) / ratio}, nil
	}
	defer func() {
		_, _ = page.EvalContext(context.WithoutCancel(ctx), fmt.Sprintf("(%s)('restore')", pageShotJS))
	}()

	scrollRoot := "null"
	if scope == shotElement {
		scrollRoot = rootExpr
	}
	var canvas *shotCanvas
	tiles := shotTiles(m.Region, m.VW, m.VH)
	for i, want := range tiles {
		text, err := run(fmt.Sprintf("'scroll', %s, %g, %g, %t", scrollRoot, want[0], want[1], i > 0 || scope == shotElement))
		if err != nil {
			return pageShot{}, err
		}
		var got [2]float64
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			return pageShot{}, errors.New("the page returned nothing")
		}
		data, err := grab()
		if err != nil {
			return pageShot{}, fmt.Errorf("capture failed: %w", err)
		}
		tile, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return pageShot{}, fmt.Errorf("capture failed: %w", err)
		}
		if canvas == nil {
			ratio, err := shotRatio(tile, m)
			if err != nil {
				return pageShot{}, err
			}
			canvas = newShotCanvas(m, ratio)
		}
		canvas.draw(tile, want, got)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, canvas.img); err != nil {
		return pageShot{}, err
	}
	return pageShot{PNG: out.Bytes(), Width: m.Region.W, Height: m.Region.H}, nil
}

// shotRatio is how many image pixels the capture has per page pixel. A
// capture whose proportions do not match the window is not the page as it
// looks, so it is refused.
func shotRatio(img image.Image, m shotMeasure) (float64, error) {
	b := img.Bounds()
	rx, ry := float64(b.Dx())/m.IW, float64(b.Dy())/m.IH
	if m.IW <= 0 || m.IH <= 0 || math.Abs(rx-ry) > 0.02*rx {
		return 0, fmt.Errorf("the capture is %dx%d, which does not match the %.0fx%.0f page window", b.Dx(), b.Dy(), m.IW, m.IH)
	}
	return rx, nil
}

// shotTiles lists the scroll positions whose view-sized pieces cover region.
func shotTiles(r shotRegion, vw, vh float64) [][2]float64 {
	var tiles [][2]float64
	for y := r.Y; y < r.Y+r.H; y += vh {
		for x := r.X; x < r.X+r.W; x += vw {
			tiles = append(tiles, [2]float64{x, y})
		}
	}
	return tiles
}

// shotCanvas joins the pieces of a region.
type shotCanvas struct {
	region shotRegion
	vw, vh float64
	ratio  float64
	img    *image.NRGBA
}

func newShotCanvas(m shotMeasure, ratio float64) *shotCanvas {
	w, h := int(math.Round(m.Region.W*ratio)), int(math.Round(m.Region.H*ratio))
	return &shotCanvas{region: m.Region, vw: m.VW, vh: m.VH, ratio: ratio, img: image.NewNRGBA(image.Rect(0, 0, w, h))}
}

// draw adds the piece photographed with the page scrolled to got, taking
// only the part from the viewport-sized cell starting at want, so pieces
// never overwrite each other where the last one was scrolled back to fit.
func (c *shotCanvas) draw(tile image.Image, want, got [2]float64) {
	x0, x1 := span(want[0], got[0], c.vw, c.region.X, c.region.W)
	y0, y1 := span(want[1], got[1], c.vh, c.region.Y, c.region.H)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	px := func(v float64) int { return int(math.Round(v * c.ratio)) }
	dst := image.Rect(px(x0-c.region.X), px(y0-c.region.Y), px(x1-c.region.X), px(y1-c.region.Y))
	src := image.Pt(px(x0-got[0])+tile.Bounds().Min.X, px(y0-got[1])+tile.Bounds().Min.Y)
	draw.Draw(c.img, dst, tile, src, draw.Src)
}

// span is the part of the region, along one axis, that a piece contributes:
// the cell starting at want, within what the page shows when scrolled to got.
func span(want, got, view, start, length float64) (from, to float64) {
	from = math.Max(math.Max(want, got), start)
	to = math.Min(math.Min(want+view, got+view), start+length)
	return from, to
}

// addScreenshot places a captured image in the design at (x, y) as an image
// layer, as one undoable edit, and selects it.
func (s *session) addScreenshot(shot pageShot, x, y float64) (*pen.Node, error) {
	file, err := s.storeImage(shot.PNG, "png")
	if err != nil {
		return nil, err
	}
	var node *pen.Node
	err = s.ws.Edit("Add screenshot", func(d *pen.Document) error {
		node = &pen.Node{Type: "rectangle", ID: d.NewID("screenshot"), Props: map[string]any{
			"name": "Screenshot", "x": x, "y": y,
			"width": roundPx(shot.Width), "height": roundPx(shot.Height),
			"fill": []any{imageFill(file, "cover")},
		}}
		d.AddChild(s.drawParent(), node)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.refresh()
	if e := s.findPath(node.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
	return node, nil
}
