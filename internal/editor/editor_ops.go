package editor

// editor_ops.go implements the EDIT clipboard, arrange and settings
// operations: cut/copy/paste/paste-to-replace, alignment, flips,
// rotation gestures and select-all.

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/markup"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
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
	defs, vars, imports, themes := s.Doc.ClipboardDeps(nodes)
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
	notes, err := d.MergeClipDefs(defs, p.Vars, nodes, p.Imports, p.Themes, p.Directory)
	if err != nil {
		return err
	}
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
		tmp, err := os.CreateTemp("", "blueline-paste-*.png")
		if err == nil {
			_, _ = tmp.Write(data)
			_ = tmp.Close()
			defer func() { _ = os.Remove(tmp.Name()) }()
			if err := s.importImage(tmp.Name(), imagePlacement{scale: 1, maxDim: 800, name: "Pasted image"}); err != nil {
				s.Status = err.Error()
			}
			return
		}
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
				if x, ok := n.Num("x"); ok {
					ref.Set("x", x+16)
				}
				if y, ok := n.Num("y"); ok {
					ref.Set("y", y+16)
				}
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
			n.ReID(newID)
			if !replace {
				if x, ok := n.Num("x"); ok {
					n.Set("x", x+16)
				}
				if y, ok := n.Num("y"); ok {
					n.Set("y", y+16)
				}
			}
			if idx >= 0 {
				d.Insert(parent, idx, n)
				idx++
			} else {
				d.AddChild(parent, n)
			}
			newNodes = append(newNodes, n)
		}
		return nil
	})
	if err != nil {
		s.Status = err.Error()
		return
	}
	_ = s.SelectByID(nodeIDs(newNodes))
}

// alignTarget returns the selected layers an align or distribute can move and
// the box they align to: the parent's for a lone layer, otherwise the union
// of the movable layers. Layers placed by auto layout are left out.
func (s *canvas) alignTarget() (movable []*ble.Expanded, ref ble.Rect, ok bool) {
	sel := s.SelectionNodes()
	for _, e := range sel {
		if _, has := s.layout().Boxes[e]; has && !s.inFlow(e) {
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
		ref, ok = s.layout().Boxes[movable[0].Parent]
		return movable, ref, ok
	}
	ref = s.layout().Boxes[movable[0]]
	for _, e := range movable[1:] {
		ref = ref.Union(s.layout().Boxes[e])
	}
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
			b := s.layout().Boxes[e]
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
	s.sortSelAxis(movable, horizontal)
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
	first, last := s.layout().Boxes[movable[0]], s.layout().Boxes[movable[len(movable)-1]]
	inner := movable[1 : len(movable)-1]
	free := lo(last) + size(last) - lo(first) - size(first) - size(last)
	for _, e := range inner {
		free -= size(s.layout().Boxes[e])
	}
	gap := free / float64(len(movable)-1)
	s.showError(s.WS.EditSimple("Distribute", func(_ *ble.Document) {
		pos := lo(first) + size(first) + gap
		for _, e := range inner {
			b := s.layout().Boxes[e]
			if horizontal {
				s.placeAt(e, pos, b.Y)
			} else {
				s.placeAt(e, b.X, pos)
			}
			pos += size(b) + gap
		}
	}))
}

func (s *canvas) sortSelAxis(list []*ble.Expanded, horizontal bool) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0; j-- {
			ba, bb := s.layout().Boxes[list[j-1]], s.layout().Boxes[list[j]]
			less := bb.Y < ba.Y
			if horizontal {
				less = bb.X < ba.X
			}
			if !less {
				break
			}
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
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
	_ = s.SelectByID([]string{f.ID})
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

func (s *canvas) beginRotate(pt P) {
	b, ok := s.SelBox()
	if !ok {
		return
	}
	g := &gesture{
		kind: gestRotate, start: s.toDoc(pt),
		baseBox: map[string]ble.Rect{}, basePos: map[string]P{},
		rotCenter: P{b.X + b.W/2, b.Y + b.H/2},
		rotStart:  map[string]float64{}, rotPos: map[string]P{},
	}
	if nodes := s.SelectionNodes(); len(nodes) == 1 {
		// a rotated node turns about the middle of its drawn shape
		if q, ok := s.quadOf(nodes[0]); ok {
			g.rotCenter = P{(q[0].X + q[2].X) / 2, (q[0].Y + q[2].Y) / 2}
		}
	}
	for _, e := range s.SelectionNodes() {
		if bb, ok := s.layout().Boxes[e]; ok {
			id := e.Path()
			g.baseBox[id] = bb
			g.rotPos[id] = P{bb.X, bb.Y}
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
func (s *canvas) applyRotate(g *gesture, dp P, snap bool) {
	c := g.rotCenter
	a0 := math.Atan2(g.start.Y-c.Y, g.start.X-c.X)
	a1 := math.Atan2(dp.Y-c.Y, dp.X-c.X)
	deg := (a1 - a0) * 180 / math.Pi
	if snap {
		deg = math.Round(deg/15) * 15
	}
	s.showError(s.WS.EditSimple("Rotate", func(_ *ble.Document) {
		for id, bb := range g.baseBox {
			e := s.FindPath(id)
			if e == nil {
				continue
			}
			base := g.rotStart[id]
			ang := (base + deg) * math.Pi / 180
			s.setProp(e, "rotation", base+deg)
			// keep the visual center fixed: rotation pivots the
			// node's own top-left, so compensate x/y. A node already
			// rotated has its centre away from the unrotated box's.
			pos := g.rotPos[id]
			mid := ble.Rotate(ble.Point{X: bb.W / 2, Y: bb.H / 2}, base)
			cx, cy := pos.X+mid.X, pos.Y+mid.Y
			sx, sy := cx-c.X, cy-c.Y
			rx := c.X + sx*math.Cos(deg*math.Pi/180) - sy*math.Sin(deg*math.Pi/180)
			ry := c.Y + sx*math.Sin(deg*math.Pi/180) + sy*math.Cos(deg*math.Pi/180)
			nx := rx - (bb.W/2*math.Cos(ang) - bb.H/2*math.Sin(ang))
			ny := ry - (bb.W/2*math.Sin(ang) + bb.H/2*math.Cos(ang))
			s.setPosition(e, nx, ny)
		}
	}))
}

// shortcutTemplate is the in-app shortcut help (⌘? / ? button). {id} stands
// for that command's keys; an item whose command is missing is left out.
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
func shortcutReference() string {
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
				return shortcutText(c)
			})
			if !missing {
				kept = append(kept, item)
			}
		}
		lines[i] = strings.Join(kept, " · ")
	}
	return strings.Join(lines, "\n")
}
