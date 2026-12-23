package session

// dom_import.go stores a captured page's images and adds its layers to the
// design as one edit (see internal/domimport).

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/imagestore"
	"cmp"
	"errors"
	"fmt"
)

type importSummary struct {
	Layers        int
	Bound         int // literals bound to design system tokens
	MissingImages int // images that could not be copied into the project
	Trimmed       int // repeated list items the capture left out
}

func (r importSummary) String() string {
	msg := fmt.Sprintf("Imported %d layers", r.Layers)
	if r.Bound > 0 {
		msg += fmt.Sprintf(", %d values bound to tokens", r.Bound)
	}
	if r.MissingImages > 0 {
		msg += fmt.Sprintf("; %d images could not be copied", r.MissingImages)
	}
	if r.Trimmed > 0 {
		msg += fmt.Sprintf("; left out %d items of long repeated lists", r.Trimmed)
	}
	return msg + "."
}

// storeImages stores the captured images the project can decode and returns
// their URLs by source.
func (s *Session) storeImages(c *domimport.Capture) (files map[string]string, missing int, err error) {
	files = map[string]string{}
	for _, src := range c.Sources() {
		data, ok := c.Image(src)
		if !ok {
			missing++
			continue
		}
		name, _, err := imagestore.Store(s.Doc.Dir(), data)
		if errors.Is(err, imagestore.ErrNotImage) {
			missing++
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		files[src] = name
	}
	return files, missing, nil
}

// DOMImport describes the result of importing a DOM capture: the id of the
// new root node, its name, and a summary of what the import did.
type DOMImport struct {
	RootID  string
	Name    string
	Summary importSummary
}

// ImportDOMCapture converts a captured DOM subtree into Blueline layers,
// placed with their top-left corner at (x, y) in document coordinates.
func (s *Session) ImportDOMCapture(capture *domimport.Capture, x, y float64) (DOMImport, error) {
	files, missing, err := s.storeImages(capture)
	if err != nil {
		return DOMImport{}, err
	}
	summary := importSummary{MissingImages: missing + capture.Placeholders(), Trimmed: capture.Trimmed}
	var root *ble.Node
	err = s.WS.Edit(cmp.Or(capture.Label(), "Import page"), func(d *ble.Document) error {
		root = capture.Build(d.IDAllocator(), files)
		root.Set("x", x)
		root.Set("y", y)
		d.AddChild(s.DrawParent(), root)
		added := map[string]bool{}
		root.Each(func(n *ble.Node) bool { added[n.ID] = true; return true })
		summary.Layers = len(added)
		summary.Bound = d.BindLiterals(func(f ble.Finding) bool { return added[f.NodeID] })
		return nil
	})
	if err != nil {
		return DOMImport{}, err
	}
	if e := s.FindPath(root.ID); e != nil {
		s.Sel = []string{e.Path()}
		s.RevealSelection = true
	}
	s.Status = summary.String()
	return DOMImport{RootID: root.ID, Name: root.Str("name"), Summary: summary}, nil
}

// CanvasBounds returns the union of the top-level layers and sections, or
// false when there are none.
func (s *Session) CanvasBounds() (ble.Rect, bool) {
	var rects []ble.Rect
	if u, ok := s.Layout().Bounds(); ok {
		rects = append(rects, u)
	}
	for _, n := range s.Doc.Sections() {
		rects = append(rects, n.SectionBox())
	}
	return ble.UnionAll(rects...)
}

// FreeSpot is the top-left for imported content: level with and to the right
// of what is already on the canvas, or the origin on an empty canvas or inside
// an entered container.
func (s *Session) FreeSpot() (x, y float64) {
	if s.DrawParent() != nil {
		return 0, 0
	}
	return s.TopLevelFreeSpot()
}

// TopLevelFreeSpot is a point to the right of the top-level layers and sections,
// level with the highest of them, or the origin in an empty design.
func (s *Session) TopLevelFreeSpot() (x, y float64) {
	box, ok := s.CanvasBounds()
	if !ok {
		return 0, 0
	}
	return box.X + box.W + tidyGap, box.Y
}

// AddScreenshot places a captured PNG of the given size in the design at (x, y) as an image
// layer, as one undoable edit, and selects it. A pageURL, the address the
// screenshot was taken at, is recorded as the design's "url" metadata.
func (s *Session) AddScreenshot(png []byte, width, height, x, y float64, pageURL string) (*ble.Node, error) {
	file, _, err := imagestore.Store(s.Doc.Dir(), png)
	if err != nil {
		return nil, err
	}
	var node *ble.Node
	err = s.WS.Edit("Add screenshot", func(d *ble.Document) error {
		node = ble.NewNode(d.NewID("screenshot"), "rectangle", map[string]any{
			"name": "Screenshot", "x": x, "y": y,
			"width": ble.RoundTo(width, 2), "height": ble.RoundTo(height, 2),
			"fill": []any{map[string]any{"type": "image", "url": file, "mode": "cover"}},
		})
		d.AddChild(s.DrawParent(), node)
		if pageURL != "" && pageURL != "about:blank" {
			d.SetMetadata("url", pageURL)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if e := s.FindPath(node.ID); e != nil {
		s.Sel = []string{e.Path()}
	}
	return node, nil
}
