package session

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"math"
	"penpoc/internal/pen"
)

// screenshot.go: the editor's own renderer (the one behind PNG export) painted
// for an agent to look at.

const (
	minScreenshotScale = 0.1
	maxScreenshotScale = 4.0
	maxScreenshotSide  = 4096 // pixels; larger regions are scaled down
)

// ScreenshotPNG renders node nodeId, or every top-level node when it is
// empty, as a PNG. Scale is clamped to a range that keeps the image
// affordable.
func (s *Session) ScreenshotPNG(nodeID string, scale float64) ([]byte, map[string]any, error) {
	if math.IsNaN(scale) || scale <= 0 {
		return nil, nil, errors.New("scale must be a positive number")
	}
	box := s.documentBox()
	if nodeID != "" {
		e := s.Layout().Find(nodeID)
		if e == nil {
			return nil, nil, fmt.Errorf("no node %q; for a node inside an instance use \"instanceId/path\"", nodeID)
		}
		box = s.Layout().Boxes[e]
	}
	if box.W <= 0 || box.H <= 0 {
		return nil, nil, errors.New("nothing to render: the region is empty")
	}
	scale = math.Min(math.Max(scale, minScreenshotScale), maxScreenshotScale)
	if side := math.Max(box.W, box.H) * scale; side > maxScreenshotSide {
		scale *= maxScreenshotSide / side
	}
	img := onWhite(s.renderRegion(box, scale)) // the model sees a page, not a transparent canvas
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, nil, err
	}
	info := map[string]any{
		"width": img.Bounds().Dx(), "height": img.Bounds().Dy(), "scale": scale,
		"bounds": BoxInfo(box),
	}
	if nodeID != "" {
		info["nodeId"] = nodeID
	}
	return buf.Bytes(), info, nil
}

func BoxInfo(r pen.Rect) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H}
}
