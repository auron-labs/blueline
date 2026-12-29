package editor

// editor_ops.go implements the EDIT clipboard, arrange and settings
// operations: cut/copy/paste/paste-to-replace, alignment, flips,
// rotation gestures and select-all.

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/imagestore"
	"blueline/internal/markup"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/transfer"
	"github.com/auron-labs/mygo/ui"
)

type clipPayload struct {
	Type  string            `json:"type"` // "blueline-clipboard"
	Nodes []json.RawMessage `json:"nodes"`
	// Defs/Vars carry the component origins and variables the copied
	// subtree depends on, so cross-document paste can import them.
	Defs      []json.RawMessage        `json:"defs,omitempty"`
	Vars      map[string]*ble.Variable `json:"vars,omitempty"`
	Imports   map[string]string        `json:"imports,omitempty"`
	Themes    map[string][]string      `json:"themes,omitempty"`
	Directory string                   `json:"directory,omitempty"`
	// Screens are the breakpoints of the copied screens, by screen id.
	Screens map[string]*ble.ResponsiveScreen `json:"screens,omitempty"`
}

const clipType = "blueline-clipboard"

// parse reads the payload's component origins and variables carried from
// its document (defs), and its layers.
func (p clipPayload) parse() (defs, nodes []*ble.Node, err error) {
	for _, raw := range p.Defs {
		n, err := ble.ParseNode(raw)
		if err != nil {
			return nil, nil, err
		}
		defs = append(defs, n)
	}
	for _, raw := range p.Nodes {
		n, err := ble.ParseNode(raw)
		if err != nil {
			return nil, nil, err
		}
		nodes = append(nodes, n)
	}
	return defs, nodes, nil
}

// copySelection serializes the selected document nodes to the clipboard;
// cut additionally deletes them.
func (s *canvas) copySelection(cut bool) {
	raw, n, err := s.clipboardString()
	if err != nil {
		s.Status = err.Error()
		return
	}
	// Not c.WriteClipboard: on X11 that text write does not replace data
	// written through mygo.Clipboard (Copy as PNG / HTML).
	mygo.Clipboard.WriteText(raw)
	if cut {
		s.deleteSelection()
	} else {
		s.Status = "Copied " + textfmt.Count(n, "layer", "layers")
	}
}

// copyScale is the PNG scale for Copy as PNG, matching the export menu.
const copyScale = 2

// copyAsPNG puts the selection (the whole document when nothing is selected)
// on the clipboard as a PNG image.
func (s *canvas) copyAsPNG() {
	data, err := s.SelectionPNG(copyScale)
	if err == nil {
		err = mygo.Clipboard.WriteImage(data)
	}
	if err != nil {
		s.Status = "Copy as PNG failed: " + err.Error()
		return
	}
	s.Status = "Copied as PNG"
}

// copyAsHTML puts the selection's HTML on the clipboard as markup and as
// plain text.
func (s *canvas) copyAsHTML() {
	html, err := s.SelectionHTML()
	if err == nil {
		markup := []byte(html)
		err = mygo.Clipboard.Write(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, markup),
			transfer.Bytes(transfer.HTML, markup),
		)))
	}
	if err != nil {
		s.Status = "Copy as HTML failed: " + err.Error()
		return
	}
	s.Status = "Copied as HTML"
}

// copyAsReact puts the selection on the clipboard as TSX components, styled
// with inline styles or with Tailwind classes.
func (s *canvas) copyAsReact(mode string) {
	label := "React"
	if mode == markup.ModeReactTailwind {
		label = "Tailwind React"
	}
	code, err := s.SelectionReact(mode)
	if err != nil {
		s.Status = "Copy as " + label + " failed: " + err.Error()
		return
	}
	mygo.Clipboard.WriteText(code)
	s.Status = "Copied as " + label
}

// clipboardPayload is the selection as it goes on the clipboard.
func (s *canvas) clipboardPayload() (clipPayload, error) {
	p := clipPayload{Type: clipType, Directory: s.Doc.Dir()}
	nodes := s.SelectedDocNodes()
	if len(nodes) == 0 {
		return p, errors.New("nothing to copy")
	}
	for _, n := range nodes {
		raw, err := json.Marshal(n)
		if err != nil {
			return p, fmt.Errorf("marshal copied node: %w", err)
		}
		p.Nodes = append(p.Nodes, raw)
	}
	for _, n := range nodes {
		if screen := s.Doc.Responsive(n.ID); screen != nil && n.Parent() == nil {
			if p.Screens == nil {
				p.Screens = map[string]*ble.ResponsiveScreen{}
			}
			p.Screens[n.ID] = screen
		}
	}
	overrides, _ := screenOverrides(p.Screens, nodes)
	defs, vars, imports, themes := s.Doc.ClipboardDeps(slices.Concat(nodes, overrides))
	for _, o := range defs {
		raw, err := json.Marshal(o)
		if err != nil {
			return p, fmt.Errorf("marshal clipboard dep: %w", err)
		}
		p.Defs = append(p.Defs, raw)
	}
	p.Vars, p.Imports, p.Themes = vars, imports, themes
	return p, nil
}

func (s *canvas) clipboardString() (string, int, error) {
	p, err := s.clipboardPayload()
	if err != nil {
		return "", 0, err
	}
	raw, err := json.Marshal(p)
	return string(raw), len(p.Nodes), err
}

// decodeClip reads a payload Blueline put on the clipboard; ok is false for
// anything else, or one with no layers.
func decodeClip(raw string) (p clipPayload, ok bool) {
	return p, json.Unmarshal([]byte(raw), &p) == nil && p.Type == clipType && len(p.Nodes) > 0
}

// adopt brings what the payload's layers depend on into d: component origins,
// variables, imports and stored images. Notes on what could not come along
// become the status.
func (s *canvas) adopt(d *ble.Document, p clipPayload, defs, nodes []*ble.Node) error {
	if s.path != nil {
		if err := ble.CheckImportsInto(s.path(), p.Imports); err != nil {
			return err
		}
	}
	overrides, store := screenOverrides(p.Screens, nodes)
	notes, err := d.MergeClipDefs(defs, p.Vars, slices.Concat(nodes, overrides), p.Imports, p.Themes, p.Directory)
	if err != nil {
		return err
	}
	store()
	for _, n := range slices.Concat(defs, nodes) {
		s.AdoptStoredImages(d, n)
	}
	if len(notes) > 0 {
		s.Status = strings.Join(notes, "; ")
	}
	return nil
}

// editCommand runs the command a menu sent the canvas, and reports whether it
// did anything.
func (s *canvas) editCommand(id string) bool {
	c := commandByID(id)
	return c != nil && c.do(s)
}

func (s *canvas) pasteAtSelection() {
	c := ui.Current()
	if sel := s.SelectionNodes(); len(sel) == 1 {
		if _, _, ok := s.slotTarget(sel[0]); ok {
			s.pasteIntoSlot(c.Clipboard().Text())
			return
		}
	}
	s.paste(false)
}

// paste inserts clipboard nodes under the current container; replace
// first deletes the selection and puts the new nodes at its spot.
// image files and raw PNG/SVG clipboard data import as layers.
func (s *canvas) paste(replace bool) {
	c := ui.Current()
	clip := c.Clipboard()
	if files, err := clip.Data(transfer.FileList, transfer.URIList).Files(); err == nil && len(files) > 0 {
		for _, f := range files {
			s.ImportPath(f)
		}
		return
	}
	if data, err := clip.Data(transfer.PNG).Read(transfer.PNG); err == nil && len(data) > 0 {
		url, cfg, err := imagestore.Store(s.Doc.Dir(), data)
		if err != nil {
			err = fmt.Errorf("image import: %w", err)
		} else {
			err = s.placeImage(url, cfg, imagePlacement{scale: 1, maxDim: 800, name: "Pasted image"})
		}
		s.showError(err)
		return
	}
	s.pasteRaw(clip.Text(), replace)
}

// pasteRaw pastes a serialized clipPayload string; SVG markup on the
// clipboard (Figma, browsers) and HTML snippets import as editable layers.
func (s *canvas) pasteRaw(raw string, replace bool) {
	if strings.HasPrefix(strings.TrimSpace(raw), "<svg") {
		if err := s.ImportSVGString(raw, "clipboard.svg"); err != nil {
			s.Status = err.Error()
		}
		return
	}
	if domimport.IsHTML(raw) {
		s.pasteHTML(raw)
		return
	}
	p, ok := decodeClip(raw)
	if !ok {
		s.Status = "Nothing to paste"
		return
	}
	var newNodes []*ble.Node
	var parent *ble.Node
	idx := -1
	var replaceNodes []*ble.Node
	if replace {
		replaceNodes = s.SelectedDocNodes()
		if len(replaceNodes) > 0 {
			parent, idx = replaceNodes[0].Parent(), replaceNodes[0].Index()
		}
	}
	if parent == nil && idx < 0 {
		parent = s.DrawParent()
	}
	defNodes, parsed, err := p.parse()
	if err != nil {
		s.Status = err.Error()
		return
	}
	err = s.WS.Edit("Paste", func(d *ble.Document) error {
		if parent != nil && parent.Doc() != d {
			// remap parent to the transaction document
			parent = d.Find(parent.ID)
		}
		if err := s.adopt(d, p, defNodes, parsed); err != nil {
			return err
		}
		for _, n := range replaceNodes {
			n.Remove()
		}
		newID := d.IDAllocator()
		for _, n := range parsed {
			// Pasting a component that already lives here creates an
			// instance of it rather than a second origin.
			if n.Reusable() && d.Find(n.ID) != nil {
				ref := ble.NewNode("", "ref", map[string]any{"ref": n.ID})
				shiftFrom(ref, n, pasteOffset)
				if w, ok := n.Num("width"); ok {
					ref.Set("width", w)
				}
				if h, ok := n.Num("height"); ok {
					ref.Set("height", h)
				}
				ref.ReID(newID)
				if idx >= 0 {
					d.Insert(parent, idx, ref)
					idx++
				} else {
					d.AddChild(parent, ref)
				}
				newNodes = append(newNodes, ref)
				continue
			}
			screen := ble.ReIDScreen(n, newID, p.Screens[n.ID])
			if !replace {
				shiftFrom(n, n, pasteOffset)
			}
			if idx >= 0 {
				d.Insert(parent, idx, n)
				idx++
			} else {
				d.AddChild(parent, n)
			}
			// Only a screen has breakpoints, so a frame pasted into another
			// leaves them behind.
			if screen != nil && parent == nil && n.Type == "frame" {
				d.SetResponsive(n.ID, screen)
			}
			newNodes = append(newNodes, n)
		}
		return nil
	})
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.showError(s.SelectByID(nodeIDs(newNodes)))
	s.sharedAcrossSizes("Added at every size", parent)
}

// alignTarget returns the selected layers an align or distribute can move and
// the box they align to: the parent's for a lone layer, otherwise the union
// of the movable layers. Layers placed by auto layout are left out.
func (s *canvas) alignTarget() (movable []*ble.Expanded, ref ble.Rect, ok bool) {
	sel := s.SelectionNodes()
	for _, e := range sel {
		if _, has := s.layout().Boxes.Get(e); has && !s.inFlow(e) {
			movable = append(movable, e)
		}
	}
	switch {
	case len(movable) == 0:
		return nil, ref, false
	case len(sel) == 1:
		if movable[0].Parent == nil {
			return nil, ref, false
		}
		ref, ok = s.layout().Boxes.Get(movable[0].Parent)
		return movable, ref, ok
	}
	boxes := make([]ble.Rect, len(movable))
	for i, e := range movable {
		boxes[i] = s.layout().Boxes.At(e)
	}
	ref, _ = ble.UnionAll(boxes...)
	return movable, ref, true
}

// alignSelection aligns the movable selected layers to their target box;
// kind: left|hcenter|right|top|vcenter|bottom.
func (s *canvas) alignSelection(kind string) {
	movable, u, ok := s.alignTarget()
	if !ok {
		return
	}
	s.showError(s.WS.EditSimple("Align "+kind, func(_ *ble.Document) {
		for _, e := range movable {
			b := s.layout().Boxes.At(e)
			nx, ny := b.X, b.Y
			switch kind {
			case "left":
				nx = u.X
			case "hcenter":
				nx = u.X + (u.W-b.W)/2
			case "right":
				nx = u.X + u.W - b.W
			case "top":
				ny = u.Y
			case "vcenter":
				ny = u.Y + (u.H-b.H)/2
			case "bottom":
				ny = u.Y + u.H - b.H
			}
			s.placeAt(e, nx, ny)
		}
	}))
}

// distributeSelection keeps the outermost movable layers where they are and
// evens out the gaps between the layers along an axis.
func (s *canvas) distributeSelection(horizontal bool) {
	movable, _, ok := s.alignTarget()
	if !ok || len(movable) < 3 {
		return
	}
	boxes := s.layout().Boxes
	slices.SortStableFunc(movable, func(a, b *ble.Expanded) int {
		if horizontal {
			return cmp.Compare(boxes.At(a).X, boxes.At(b).X)
		}
		return cmp.Compare(boxes.At(a).Y, boxes.At(b).Y)
	})
	lo := func(b ble.Rect) float64 {
		if horizontal {
			return b.X
		}
		return b.Y
	}
	size := func(b ble.Rect) float64 {
		if horizontal {
			return b.W
		}
		return b.H
	}
	first, last := s.layout().Boxes.At(movable[0]), s.layout().Boxes.At(movable[len(movable)-1])
	inner := movable[1 : len(movable)-1]
	free := lo(last) + size(last) - lo(first) - size(first) - size(last)
	for _, e := range inner {
		free -= size(s.layout().Boxes.At(e))
	}
	gap := free / float64(len(movable)-1)
	s.showError(s.WS.EditSimple("Distribute", func(_ *ble.Document) {
		pos := lo(first) + size(first) + gap
		for _, e := range inner {
			b := s.layout().Boxes.At(e)
			if horizontal {
				s.placeAt(e, pos, b.Y)
			} else {
				s.placeAt(e, b.X, pos)
			}
			pos += size(b) + gap
		}
	}))
}

func (s *canvas) flip(horizontal bool) {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return
	}
	key := "flipX"
	if !horizontal {
		key = "flipY"
	}
	s.showError(s.WS.EditSimple("Flip", func(d *ble.Document) {
		for _, e := range sel {
			cur, _ := d.EvalBool(e.Node, key, s.Doc.ThemeAt(e))
			s.setProp(e, key, !cur)
		}
	}))
}

func (s *canvas) selectAll() {
	list := s.layout().Roots
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			list = e.Children
		}
	}
	s.Sel = s.Sel[:0]
	for _, e := range list {
		s.Sel = append(s.Sel, e.Path())
	}
}

func (s *canvas) wrapFrame() {
	nodes := s.SelectedDocNodes()
	if len(nodes) == 0 {
		return
	}
	f, err := s.WS.WrapInFrame(nodes)
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.showError(s.SelectByID([]string{f.ID}))
	s.sharedAcrossSizes(everySizeStatus, f.Parent())
}

func (s *canvas) setFlex(on bool) {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return
	}
	s.showError(s.WS.EditSimple("Layout", func(_ *ble.Document) {
		for _, e := range sel {
			if !session.IsContainer(e.Node) {
				continue
			}
			if on {
				s.setProp(e, "layout", "horizontal")
			} else {
				s.setProp(e, "layout", "none")
			}
		}
	}))
}

func (s *canvas) beginRotate(pt ble.Point) {
	b, ok := s.SelBox()
	if !ok || s.desktopOnly("rotate by dragging", s.SelectionNodes()...) {
		return
	}
	g := &gesture{
		kind: gestRotate, start: s.toDoc(pt),
		baseBox: map[string]ble.Rect{}, basePos: map[string]ble.Point{},
		rotCenter: b.Centre(),
		rotStart:  map[string]float64{}, rotPos: map[string]ble.Point{},
	}
	if nodes := s.SelectionNodes(); len(nodes) == 1 {
		// a rotated node turns about the middle of its drawn shape
		if q, ok := s.quadOf(nodes[0]); ok {
			g.rotCenter = ble.Point{X: (q[0].X + q[2].X) / 2, Y: (q[0].Y + q[2].Y) / 2}
		}
	}
	for _, e := range s.SelectionNodes() {
		if bb, ok := s.layout().Boxes.Get(e); ok {
			id := e.Path()
			g.baseBox[id] = bb
			g.rotPos[id] = ble.Point{X: bb.X, Y: bb.Y}
			if n := s.DocNode(e); n != nil {
				r, _ := s.Doc.EvalNum(n, "rotation", s.Doc.ThemeAt(e))
				g.rotStart[id] = r
			}
		}
	}
	s.WS.BeginGesture()
	s.drag = g
}

// applyRotate rotates the selection around its union center; shift
// snaps to 15°.
func (s *canvas) applyRotate(g *gesture, dp ble.Point, snap bool) {
	c := g.rotCenter
	a0 := math.Atan2(g.start.Y-c.Y, g.start.X-c.X)
	a1 := math.Atan2(dp.Y-c.Y, dp.X-c.X)
	deg := (a1 - a0) * 180 / math.Pi
	if snap {
		deg = math.Round(deg/15) * 15
	}
	turn := ble.Rotation(deg, c)
	s.showError(s.WS.EditSimple("Rotate", func(_ *ble.Document) {
		for id, bb := range g.baseBox {
			e := s.FindPath(id)
			if e == nil {
				continue
			}
			base := g.rotStart[id]
			s.setProp(e, "rotation", base+deg)
			// Rotation pivots the node's own top-left, so x and y move to
			// keep its centre where the turn takes it. A node already rotated
			// has its centre away from the unrotated box's.
			half := ble.Point{X: bb.W / 2, Y: bb.H / 2}
			centre := turn.Apply(g.rotPos[id].Add(ble.Rotate(half, base)))
			at := centre.Sub(ble.Rotate(half, base+deg))
			s.setPosition(e, at.X, at.Y)
		}
	}))
}

// shortcutTemplate is the in-app shortcut help (⌘? / ? button). {id} stands
// for that command's keys; an item whose command is missing is left out.
//
//nolint:gocritic // the modifiers held with the mouse are no command's binding
const shortcutTemplate = `Tools       {tool.select} select · {tool.pan} pan · {tool.scale} scale · {tool.frame} frame · {tool.section} section · {tool.rectangle} rect · {tool.ellipse} ellipse · {tool.text} text · {tool.note} note · {tool.comment} comment · {tool.line} line
Canvas      Space/middle-drag pan · ⌘scroll zoom · ⇧scroll pan-X · {zoomIn} {zoomOut} {zoomActual} zoom · {zoomFitAll} fit · {zoomFitSelection} fit sel · hold Z click/drag zoom in · Z⌥click zoom out
Select      click a screen, then the elements inside it · ⌘click deepest · ⇧click add · marquee · Enter children · ⇧Enter parent · Esc exit/clear · {selectAll} all · {find} find
Scale       {tool.scale}, then drag a handle: size, strokes, effects, radii and text scale together · ⌥ from centre
Edit        {copy} copy · {cut} cut · {paste} paste · {pasteReplace} paste-replace · {copyAsPNG} copy as PNG · {copyAsHTML} copy as HTML · {captureWindow} capture window · {duplicate} duplicate · ⌫/Del delete
Arrange     {group} group · {ungroup} ungroup · {wrapFrame} frame · {sendBackward} {bringForward} reorder · {autoLayout} {removeAutoLayout} flex · {flipHorizontal} {flipVertical} flip · {alignTop} {alignLeft} {alignBottom} {alignRight} align · {alignHCenter} {alignVCenter} center
Text        {bold} bold · {italic} italic · {fontSizeDown} {fontSizeUp} size · {fontWeightDown} {fontWeightUp} weight · {letterSpacingDown} {letterSpacingUp} letter spacing · {lineHeightDown} {lineHeightUp} line height
Component   {createComponent} create · {detachInstance} detach · {replaceInsideInstance} replace inside instance
View        {pixelGrid} pixel grid · {snapToPixel} snap-pixel · arrows nudge (⇧ = big) · {browser} browser · ⌘1–9 project
Section     {tool.section} around the selected screens, or draw one · drag its title or outline to move it · double-click the title to rename · drag screens in or out
Layers      click select · double-click rename · eye hide · drag reparent · right-click menu (also on the canvas)
Undo        {undo} undo · {redo} redo`

var shortcutPlaceholder = regexp.MustCompile(`\{([A-Za-z.]+)\}`)

// shortcutReference is the shortcut help with each command's current keys.
func (p *prefs) shortcutReference() string {
	lines := strings.Split(shortcutTemplate, "\n")
	for i, line := range lines {
		var kept []string
		for item := range strings.SplitSeq(line, " · ") {
			missing := false
			item = shortcutPlaceholder.ReplaceAllStringFunc(item, func(m string) string {
				c := commandByID(m[1 : len(m)-1])
				if c == nil {
					missing = true
					return ""
				}
				return p.shortcutText(c)
			})
			if !missing {
				kept = append(kept, item)
			}
		}
		lines[i] = strings.Join(kept, " · ")
	}
	return strings.Join(lines, "\n")
}
