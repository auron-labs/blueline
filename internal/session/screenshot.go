package session

import (
	"blueline/internal/ble"
	"blueline/internal/session/imageenc"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// screenshot.go: the editor's own renderer (the one behind PNG export) painted
// for an agent to look at.

const (
	minScreenshotScale   = 0.1
	maxScreenshotScale   = 4.0
	maxScreenshotSide    = 4096   // pixels; larger regions are scaled down
	targetScreenshotSide = 1024.0 // pixels; the default size of the longer side
)

// ScreenshotPNG renders node nodeId, or every top-level node when it is
// empty, as a PNG. A region crops the render: its x and y are relative to the
// node's box with nodeId and are document coordinates without. A nil scale is
// the scale that fits the longer side within about 1024 pixels, never above 1,
// or for a region large enough upscaling to about 1024 pixels so that small
// text stays legible. Scale is clamped to a range that keeps the image
// affordable. A theme renders the top-level frames in those modes instead,
// without changing the document or what the editor shows.
//
// onMain runs a step where the session may be used, the main thread while the
// app has a window, and waits for it. Call ScreenshotPNG off that thread:
// making the pixels can take many seconds, as blurs, noise and blends run a
// pixel at a time on the CPU.
func (s *Session) ScreenshotPNG(onMain func(func()), nodeID string, scaleArg *float64, region *ble.Rect, theme ble.Theme) ([]byte, map[string]any, error) {
	var o *offscreen
	var info map[string]any
	var err error
	onMain(func() { o, info, err = s.paintScreenshot(nodeID, scaleArg, region, theme) })
	if err != nil {
		return nil, nil, err
	}
	defer onMain(o.giveBack)
	var buf bytes.Buffer
	if err := imageenc.PNG(&buf, imageenc.OnWhite(o.image())); err != nil { // the model sees a page, not a transparent canvas
		return nil, nil, fmt.Errorf("encode screenshot: %w", err)
	}
	return buf.Bytes(), info, nil
}

// paintScreenshot paints the picture ScreenshotPNG describes, without making
// its pixels, and returns the window holding it, for the caller to give back,
// and the picture's details.
func (s *Session) paintScreenshot(nodeID string, scaleArg *float64, region *ble.Rect, theme ble.Theme) (*offscreen, map[string]any, error) {
	if scaleArg != nil && (math.IsNaN(*scaleArg) || *scaleArg <= 0) {
		return nil, nil, errors.New("scale must be a positive number")
	}
	if region != nil && (math.IsNaN(region.W) || math.IsNaN(region.H) || region.W <= 0 || region.H <= 0) {
		return nil, nil, errors.New("region width and height must be greater than 0")
	}
	if len(theme) > 0 {
		if err := s.checkTheme(theme); err != nil {
			return nil, nil, err
		}
		defer s.showFramesIn(nodeID, theme)()
	}
	box := s.documentBox()
	if nodeID != "" {
		e := s.Layout().Find(nodeID)
		if e == nil {
			return nil, nil, fmt.Errorf("no node %q; for a node inside an instance use \"instanceId/path\"", nodeID)
		}
		box = s.Layout().Boxes.At(e)
	}
	if box.W <= 0 || box.H <= 0 {
		return nil, nil, errors.New("nothing to render: the region is empty")
	}
	if region != nil {
		origin := ble.Rect{}
		if nodeID != "" {
			origin = ble.Rect{X: box.X, Y: box.Y}
		}
		box = ble.Rect{X: origin.X + region.X, Y: origin.Y + region.Y, W: region.W, H: region.H}
	}
	fit := targetScreenshotSide / math.Max(box.W, box.H)
	var factor float64
	switch {
	case scaleArg != nil:
		factor = *scaleArg
	case region != nil:
		factor = math.Max(math.Min(maxScreenshotScale, fit), 1)
	default:
		factor = math.Min(fit, 1)
	}
	scale := math.Min(math.Max(factor, minScreenshotScale), maxScreenshotScale)
	if side := math.Max(box.W, box.H) * scale; side > maxScreenshotSide {
		scale *= maxScreenshotSide / side
	}
	o := borrowOffscreen()
	s.paintRegion(o, box, scale, s.Layout().Roots, true, s.extents)
	info := map[string]any{
		"width": int(box.W * scale), "height": int(box.H * scale), "scale": scale,
		"bounds": BoxInfo(box),
	}
	if nodeID != "" {
		info["nodeId"] = nodeID
	}
	if region != nil {
		info["region"] = BoxInfo(box)
	}
	if len(theme) > 0 {
		info["theme"] = theme
	}
	return o, info, nil
}

// ViewAt is a session over a copy of the design in which the screen holding
// nodeID is shown at a breakpoint's preview size, or width wide, for rendering.
// This session and its design are left as they are.
func (s *Session) ViewAt(nodeID, breakpoint string, width float64) (*Session, error) {
	head, _, _ := strings.Cut(nodeID, "/")
	n := s.Doc.FindLocal(head)
	if n == nil {
		return nil, fmt.Errorf("no node %q", nodeID)
	}
	for n.Parent() != nil {
		n = n.Parent()
	}
	doc := s.Doc.Clone()
	if err := doc.ShowScreen(n.ID, breakpoint, width); err != nil {
		return nil, err
	}
	view := New(doc)
	view.meas, view.images = s.meas, s.images
	view.InvalidateLayout()
	return view, nil
}

// checkTheme rejects an axis or mode the design does not have.
func (s *Session) checkTheme(theme ble.Theme) error {
	themes := s.Doc.AvailableThemes()
	for _, axis := range slices.Sorted(maps.Keys(theme)) {
		modes, ok := themes[axis]
		if !ok {
			return fmt.Errorf("theme axis %q does not exist (has %s)", axis, strings.Join(slices.Sorted(maps.Keys(themes)), ", "))
		}
		if !slices.Contains(modes, theme[axis]) {
			return fmt.Errorf("theme axis %q has no mode %q (has %s)", axis, theme[axis], strings.Join(modes, ", "))
		}
	}
	return nil
}

// showFramesIn shows the top-level frame holding nodeId, or every top-level
// node when it is empty, in theme's modes over any it shows otherwise, and
// returns the function that puts the previous modes and layout back. The
// layout is stale in between, so call it within the same turn on the main
// thread that the editor paints on.
func (s *Session) showFramesIn(nodeID string, theme ble.Theme) (restore func()) {
	var ids []string
	if nodeID == "" {
		for _, r := range s.Layout().Roots {
			ids = append(ids, r.Node.ID)
		}
	} else if e := s.Layout().Find(nodeID); e != nil {
		for e.Parent != nil {
			e = e.Parent
		}
		ids = []string{e.Node.ID}
	}
	saved := s.Doc.FrameThemes
	shown := maps.Clone(saved)
	if shown == nil {
		shown = map[string]ble.Theme{}
	}
	for _, id := range ids {
		frame := maps.Clone(shown[id])
		if frame == nil {
			frame = ble.Theme{}
		}
		maps.Copy(frame, theme)
		shown[id] = frame
	}
	s.Doc.FrameThemes = shown
	s.InvalidateLayout()
	return func() {
		s.Doc.FrameThemes = saved
		s.InvalidateLayout()
	}
}

// BoxInfo describes r as x, y, width and height for screenshot metadata.
func BoxInfo(r ble.Rect) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H}
}
