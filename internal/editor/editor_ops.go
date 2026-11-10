package editor

// editor_ops.go implements the EDIT clipboard, arrange and settings
// operations: cut/copy/paste/paste-to-replace, alignment, flips,
// rotation gestures, select-all, and the app-level editor preferences
// (nudge sizes, wheel zoom, pixel grid, reduced motion, appearance)
// stored separately from documents in ~/.config/penpoc/prefs.json.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// ---------- preferences (EDIT-01/04/07) ----------

type prefs struct {
	NudgeSmall   float64 `json:"nudgeSmall"`
	NudgeBig     float64 `json:"nudgeBig"`
	WheelZoom    bool    `json:"wheelZoom"`   // scroll zooms without holding Cmd
	InvertWheel  bool    `json:"invertWheel"` // reverse zoom direction
	SnapPixel    bool    `json:"snapPixel"`
	PixelGrid    bool    `json:"pixelGrid"`
	ReduceMotion bool    `json:"reduceMotion"`
	Appearance   string  `json:"appearance"` // "system" | "light" | "dark"

	DefaultAgent string                 `json:"defaultAgent,omitempty"` // agent provider new Agent panels start with
	AgentChoices map[string]agentChoice `json:"agentChoices,omitempty"` // model and effort per agent provider
	Skills       []string               `json:"skills,omitempty"`       // SKILL.md files the person added to the Agent composer
}

var appPrefs = prefs{NudgeSmall: 1, NudgeBig: 10, Appearance: "system"}

func prefsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "penpoc", "prefs.json"), nil
}

func loadPrefs() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &appPrefs)
	if appPrefs.NudgeSmall <= 0 {
		appPrefs.NudgeSmall = 1
	}
	if appPrefs.NudgeBig <= 0 {
		appPrefs.NudgeBig = 10
	}
}

func (p *prefs) save() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	raw, _ := json.MarshalIndent(p, "", "  ")
	_ = os.WriteFile(path, raw, 0o600)
}

// applyAppearance applies the appearance preference to a window root.
func applyAppearance(c *ui.Context) {
	c.SetTheme(appearanceTheme(c))
}

// ---------- clipboard (EDIT-05) ----------

// clipPayload is what copy/cut put on the system clipboard.
type clipPayload struct {
	Type  string            `json:"type"` // "penpoc-clipboard"
	Nodes []json.RawMessage `json:"nodes"`
	// Defs/Vars carry the component origins and variables the copied
	// subtree depends on, so cross-document paste can import them.
	Defs      []json.RawMessage        `json:"defs,omitempty"`
	Vars      map[string]*pen.Variable `json:"vars,omitempty"`
	Imports   map[string]string        `json:"imports,omitempty"`
	Themes    map[string][]string      `json:"themes,omitempty"`
	Directory string                   `json:"directory,omitempty"`
}

const clipType = "penpoc-clipboard"

// copySelection serializes the selected document nodes to the clipboard;
// cut additionally deletes them.
func (s *session) copySelection(cut bool) {
	raw, n, err := s.clipboardString()
	if err != nil {
		s.status = err.Error()
		return
	}
	// Not c.WriteClipboard: on X11 that text write does not replace data
	// written through mygo.Clipboard (Copy as PNG / HTML).
	mygo.Clipboard.WriteText(raw)
	if cut {
		s.deleteSelection()
	} else {
		s.status = fmt.Sprintf("Copied %d layer(s)", n)
	}
}

// copyScale is the PNG scale for Copy as PNG, matching the export menu.
const copyScale = 2

// copyAsPNG puts the selection (the whole document when nothing is selected)
// on the clipboard as a PNG image — EDIT-05.
func (s *session) copyAsPNG() {
	data, err := s.selectionPNG(copyScale)
	if err == nil {
		err = mygo.Clipboard.WriteImage(data)
	}
	if err != nil {
		s.status = "Copy as PNG failed: " + err.Error()
		return
	}
	s.status = "Copied as PNG"
}

// copyAsHTML puts the selection's HTML on the clipboard as markup and as
// plain text — EDIT-05.
func (s *session) copyAsHTML() {
	markup := []byte(s.selectionHTML())
	err := mygo.Clipboard.Write(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, markup),
		transfer.Bytes(transfer.HTML, markup),
	)))
	if err != nil {
		s.status = "Copy as HTML failed: " + err.Error()
		return
	}
	s.status = "Copied as HTML"
}

// copyAsReact puts the selection on the clipboard as TSX components, styled
// with inline styles or with Tailwind classes.
func (s *session) copyAsReact(mode string) {
	label := "React"
	if mode == htmlReactTailwind {
		label = "Tailwind React"
	}
	code, err := s.selectionReact(mode)
	if err != nil {
		s.status = "Copy as " + label + " failed: " + err.Error()
		return
	}
	mygo.Clipboard.WriteText(code)
	s.status = "Copied as " + label
}

// clipboardString builds the clipboard payload for the selection.
func (s *session) clipboardString() (string, int, error) {
	p := clipPayload{Type: clipType, Directory: s.doc.Dir()}
	var nodes []*pen.Node
	for _, e := range s.selectionNodes() {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return "", 0, fmt.Errorf("nothing to copy")
	}
	for _, n := range nodes {
		raw, err := json.Marshal(n)
		if err != nil {
			return "", 0, err
		}
		p.Nodes = append(p.Nodes, raw)
	}
	defs, vars, imports, themes := s.doc.ClipboardDeps(nodes)
	for _, o := range defs {
		raw, err := json.Marshal(o)
		if err != nil {
			return "", 0, err
		}
		p.Defs = append(p.Defs, raw)
	}
	p.Vars, p.Imports, p.Themes = vars, imports, themes
	raw, err := json.Marshal(p)
	return string(raw), len(nodes), err
}

// editCommand performs an Edit menu command on the canvas.
func (s *session) editCommand(c *ui.Context, name string) bool {
	switch name {
	case "copy":
		s.copySelection(false)
	case "cut":
		s.copySelection(true)
	case "paste":
		s.pasteAtSelection(c)
	case "undo":
		s.ws.Undo()
	case "redo":
		s.ws.Redo()
	case "selectAll":
		s.selectAll()
	case "delete":
		s.deleteSelection()
	default:
		return false
	}
	return true
}

// pasteAtSelection pastes into the selected slot, else as a normal paste.
func (s *session) pasteAtSelection(c *ui.Context) {
	if sel := s.selectionNodes(); len(sel) == 1 {
		if _, _, ok := s.slotTarget(sel[0]); ok {
			s.pasteIntoSlot(c.ReadClipboard())
			return
		}
	}
	s.paste(c, false)
}

// paste inserts clipboard nodes under the current container; replace
// first deletes the selection and puts the new nodes at its spot.
// IO-01: image files and raw PNG/SVG clipboard data import as layers.
func (s *session) paste(c *ui.Context, replace bool) {
	if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
		for _, f := range files {
			s.importPath(f)
		}
		return
	}
	if data, err := mygo.Clipboard.ReadFormat(transfer.PNG); err == nil && len(data) > 0 {
		tmp, err := os.CreateTemp("", "penpoc-paste-*.png")
		if err == nil {
			tmp.Write(data)
			tmp.Close()
			defer os.Remove(tmp.Name())
			if err := s.ImportImageFile(tmp.Name()); err != nil {
				s.status = err.Error()
			}
			return
		}
	}
	s.pasteRaw(c.ReadClipboard(), replace)
}

// pasteRaw pastes a serialized clipPayload string; SVG markup on the
// clipboard (Figma, browsers) imports as editable layers (IO-01/02).
func (s *session) pasteRaw(raw string, replace bool) {
	if strings.HasPrefix(strings.TrimSpace(raw), "<svg") {
		if err := s.ImportSVGString(raw, "clipboard.svg"); err != nil {
			s.status = err.Error()
		}
		return
	}
	var p clipPayload
	if json.Unmarshal([]byte(raw), &p) != nil || p.Type != clipType || len(p.Nodes) == 0 {
		s.status = "Nothing to paste"
		return
	}
	var newNodes []*pen.Node
	var parent *pen.Node
	idx := -1
	var replaceNodes []*pen.Node
	if replace {
		for _, e := range s.selectionNodes() {
			if n := s.docNode(e); n != nil {
				replaceNodes = append(replaceNodes, n)
			}
		}
		if len(replaceNodes) > 0 {
			parent, idx = replaceNodes[0].Parent(), replaceNodes[0].Index()
		}
	}
	if parent == nil && idx < 0 {
		parent = s.drawParent()
	}
	// carried origins/variables from another document
	var defNodes []*pen.Node
	for _, rawD := range p.Defs {
		dn, err := pen.ParseNode(rawD)
		if err != nil {
			s.status = err.Error()
			return
		}
		defNodes = append(defNodes, dn)
	}
	var parsed []*pen.Node
	for _, rawN := range p.Nodes {
		n, err := pen.ParseNode(rawN)
		if err != nil {
			s.status = err.Error()
			return
		}
		parsed = append(parsed, n)
	}
	err := s.ws.Edit("Paste", func(d *pen.Document) error {
		if parent != nil && parent.Doc() != d {
			// remap parent to the transaction document
			parent = d.Find(parent.ID)
		}
		notes, err := d.MergeClipDefs(defNodes, p.Vars, parsed, p.Imports, p.Themes, p.Directory)
		if err != nil {
			return err
		}
		if len(notes) > 0 {
			s.status = strings.Join(notes, "; ")
		}
		for _, n := range replaceNodes {
			n.Remove()
		}
		for _, n := range parsed {
			// Pasting a component that already lives here creates an
			// instance of it rather than a second origin (COMP-01).
			if n.Reusable() && d.Find(n.ID) != nil {
				ref := &pen.Node{Type: "ref", Props: map[string]any{"ref": n.ID}}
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
				reID(d, ref)
				if idx >= 0 {
					d.Insert(parent, idx, ref)
					idx++
				} else {
					d.AddChild(parent, ref)
				}
				newNodes = append(newNodes, ref)
				continue
			}
			reID(d, n)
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
		s.status = err.Error()
		s.refresh()
		return
	}
	s.refresh()
	s.sel = nil
	for _, n := range newNodes {
		if e := s.findPath(n.ID); e != nil {
			s.sel = append(s.sel, s.pathOf(e))
		}
	}
}

// ---------- arrange (EDIT-05) ----------

// alignTarget returns the selected layers an align or distribute can move and
// the box they align to: the parent's for a lone layer, otherwise the union
// of the movable layers. Layers placed by auto layout are left out.
func (s *session) alignTarget() (movable []*pen.Expanded, ref pen.Rect, ok bool) {
	sel := s.selectionNodes()
	for _, e := range sel {
		if _, has := s.boxes[e]; has && !s.inFlow(e) {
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
		ref, ok = s.boxes[movable[0].Parent]
		return movable, ref, ok
	}
	ref = s.boxes[movable[0]]
	for _, e := range movable[1:] {
		ref = union(ref, s.boxes[e])
	}
	return movable, ref, true
}

// alignSelection aligns the movable selected layers to their target box;
// kind: left|hcenter|right|top|vcenter|bottom.
func (s *session) alignSelection(kind string) {
	movable, u, ok := s.alignTarget()
	if !ok {
		return
	}
	s.ws.EditSimple("Align "+kind, func(d *pen.Document) {
		for _, e := range movable {
			b := s.boxes[e]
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
	})
}

// distributeSelection keeps the outermost movable layers where they are and
// evens out the gaps between the layers along an axis.
func (s *session) distributeSelection(horizontal bool) {
	movable, _, ok := s.alignTarget()
	if !ok || len(movable) < 3 {
		return
	}
	s.sortSelAxis(movable, horizontal)
	lo := func(b pen.Rect) float64 {
		if horizontal {
			return b.X
		}
		return b.Y
	}
	size := func(b pen.Rect) float64 {
		if horizontal {
			return b.W
		}
		return b.H
	}
	first, last := s.boxes[movable[0]], s.boxes[movable[len(movable)-1]]
	inner := movable[1 : len(movable)-1]
	free := lo(last) + size(last) - lo(first) - size(first) - size(last)
	for _, e := range inner {
		free -= size(s.boxes[e])
	}
	gap := free / float64(len(movable)-1)
	s.ws.EditSimple("Distribute", func(d *pen.Document) {
		pos := lo(first) + size(first) + gap
		for _, e := range inner {
			b := s.boxes[e]
			if horizontal {
				s.placeAt(e, pos, b.Y)
			} else {
				s.placeAt(e, b.X, pos)
			}
			pos += size(b) + gap
		}
	})
}

// sortSelAxis sorts expanded nodes by their laid-out box position.
func (s *session) sortSelAxis(list []*pen.Expanded, horizontal bool) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0; j-- {
			ba, bb := s.boxes[list[j-1]], s.boxes[list[j]]
			less := false
			if horizontal {
				less = bb.X < ba.X
			} else {
				less = bb.Y < ba.Y
			}
			if !less {
				break
			}
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}

// flip toggles flipX/flipY on every selected node.
func (s *session) flip(horizontal bool) {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return
	}
	key := "flipX"
	if !horizontal {
		key = "flipY"
	}
	s.ws.EditSimple("Flip", func(d *pen.Document) {
		for _, e := range sel {
			cur, _ := d.EvalBool(e.Node, key, s.themeOf(e))
			s.setProp(e, key, !cur)
		}
	})
}

// selectAll selects every node at the current level.
func (s *session) selectAll() {
	list := s.roots
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			list = e.Children
		}
	}
	s.sel = s.sel[:0]
	for _, e := range list {
		s.sel = append(s.sel, s.pathOf(e))
	}
}

// wrapFrame wraps the selection in a new frame (⌘⌥G).
func (s *session) wrapFrame() {
	sel := s.selectionNodes()
	var nodes []*pen.Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return
	}
	f, err := s.ws.WrapInFrame(nodes)
	if err != nil {
		s.status = err.Error()
		return
	}
	s.refresh()
	if e := s.findPath(f.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
}

// setFlex adds or removes a horizontal layout on selected frames (⇧A / ⇧⌥A).
func (s *session) setFlex(on bool) {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return
	}
	s.ws.EditSimple("Layout", func(d *pen.Document) {
		for _, e := range sel {
			if !isContainer(e.Node) {
				continue
			}
			if on {
				s.setProp(e, "layout", "horizontal")
			} else {
				s.setProp(e, "layout", "none")
			}
		}
	})
}

// ---------- rotation (EDIT-06) ----------

// beginRotate starts a rotate gesture around the selection-box center.
func (s *session) beginRotate(pt P) {
	b, ok := s.selBox()
	if !ok {
		return
	}
	g := &gesture{kind: "rotate", start: s.toDoc(pt),
		baseBox: map[string]pen.Rect{}, basePos: map[string]P{},
		rotCenter: P{b.X + b.W/2, b.Y + b.H/2},
		rotStart:  map[string]float64{}, rotPos: map[string]P{}}
	if nodes := s.selectionNodes(); len(nodes) == 1 {
		// a rotated node turns about the middle of its drawn shape
		if q, ok := s.quadOf(nodes[0]); ok {
			g.rotCenter = P{(q[0].X + q[2].X) / 2, (q[0].Y + q[2].Y) / 2}
		}
	}
	for _, e := range s.selectionNodes() {
		if bb, ok := s.boxes[e]; ok {
			id := s.pathOf(e)
			g.baseBox[id] = bb
			g.rotPos[id] = P{bb.X, bb.Y}
			if n := s.docNode(e); n != nil {
				r, _ := s.doc.EvalNum(n, "rotation", s.themeOf(e))
				g.rotStart[id] = r
			}
		}
	}
	s.ws.BeginGesture()
	s.drag = g
}

// applyRotate rotates the selection around its union center; shift
// snaps to 15°.
func (s *session) applyRotate(g *gesture, dp P, snap bool) {
	c := g.rotCenter
	a0 := math.Atan2(g.start.Y-c.Y, g.start.X-c.X)
	a1 := math.Atan2(dp.Y-c.Y, dp.X-c.X)
	deg := (a1 - a0) * 180 / math.Pi
	if snap {
		deg = math.Round(deg/15) * 15
	}
	s.ws.EditSimple("Rotate", func(d *pen.Document) {
		for id, bb := range g.baseBox {
			e := s.findPath(id)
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
			mid := rotate(P{bb.W / 2, bb.H / 2}, base)
			cx, cy := pos.X+mid.X, pos.Y+mid.Y
			sx, sy := cx-c.X, cy-c.Y
			rx := c.X + sx*math.Cos(deg*math.Pi/180) - sy*math.Sin(deg*math.Pi/180)
			ry := c.Y + sx*math.Sin(deg*math.Pi/180) + sy*math.Cos(deg*math.Pi/180)
			nx := rx - (bb.W/2*math.Cos(ang) - bb.H/2*math.Sin(ang))
			ny := ry - (bb.W/2*math.Sin(ang) + bb.H/2*math.Cos(ang))
			s.setPosition(e, nx, ny)
		}
	})
}

// shortcutReference is the in-app shortcut help (⌘? / ? button) — EDIT-05.
const shortcutReference = `Tools       V select · H pan · K scale · F frame · R rect · O ellipse · T text · N note · C comment · L line
Canvas      Space/middle-drag pan · ⌘scroll zoom · ⇧scroll pan-X · ⌘+/−/0 zoom · ⇧1 fit · ⇧2 fit sel · hold Z click/drag zoom in · Z⌥click zoom out
Select      click a screen, then the elements inside it · ⌘click deepest · ⇧click add · marquee · Enter children · ⇧Enter parent · Esc exit/clear · ⌘A all
Scale       K, then drag a handle: size, strokes, effects, radii and text scale together · ⌥ from centre
Edit        ⌘C/X/V copy/cut/paste · ⌘⇧R paste-replace · ⌘⇧C copy as PNG · ⌘⌥C copy as HTML · ⌘D duplicate · ⌫/Del delete
Arrange     ⌘G/⌘⇧G group · ⌘⌥G frame · [ ] reorder · ⇧A/⇧⌥A flex · ⇧H/⇧V flip · ⌥WASD align · ⌥H/V center
Text        ⌘B bold · ⌘I italic · ⌘⇧, . size · ⌘⌥, . weight · ⌥, . letter spacing · ⌥⇧, . line height
Component   ⌘⌥K create · ⌘⌥X detach
View        ⌘' pixel grid · ⌘⇧' snap-pixel · arrows nudge (⇧ = big) · ⌘⇧B browser
Layers      click select · double-click rename · eye hide · drag reparent · right-click menu
Undo        ⌘Z undo · ⌘⇧Z/⌘Y redo`
