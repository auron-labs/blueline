package editor

// editor_ops.go implements the EDIT clipboard, arrange and settings
// operations: cut/copy/paste/paste-to-replace, alignment, flips,
// rotation gestures, select-all, and the app-level editor preferences
// (nudge sizes, wheel zoom, pixel grid, reduced motion, appearance)
// stored separately from documents in ~/.config/blueline/prefs.json.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/errreport"
	"blueline/internal/markup"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type prefs struct {
	NudgeSmall   float64 `json:"nudgeSmall"`
	NudgeBig     float64 `json:"nudgeBig"`
	WheelZoom    bool    `json:"wheelZoom"`   // scroll zooms without holding Cmd
	InvertWheel  bool    `json:"invertWheel"` // reverse zoom direction
	SnapPixel    bool    `json:"snapPixel"`
	PixelGrid    bool    `json:"pixelGrid"`
	ReduceMotion bool    `json:"reduceMotion"`
	Appearance   string  `json:"appearance"` // "system" | "light" | "dark"

	SidebarWidth   float32 `json:"sidebarWidth,omitempty"`   // left sidebar width; 0 is the default
	InspectorWidth float32 `json:"inspectorWidth,omitempty"` // inspector width; 0 is the default

	DefaultAgent string                 `json:"defaultAgent,omitempty"` // agent provider new Agent panels start with
	AgentChoices map[string]agentChoice `json:"agentChoices,omitempty"` // model and effort per agent provider
	PinnedModels map[string][]string    `json:"pinnedModels,omitempty"` // models pinned to the top of the model menu per agent provider
	Skills       []string               `json:"skills,omitempty"`       // SKILL.md files the person added to the Agent composer
}

var appPrefs = prefs{NudgeSmall: 1, NudgeBig: 10, Appearance: "system"}

func prefsPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prefs.json"), nil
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
	loaded := appPrefs
	if err := json.Unmarshal(raw, &loaded); err != nil {
		errreport.Capture(fmt.Errorf("read prefs.json: %w", err))
		return
	}
	appPrefs = loaded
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
	saveAppJSON(path, p)
}

// saveAppJSON writes a per-user file. A failure is not shown to the person
// but is reported.
func saveAppJSON(path string, v any) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}
	if err == nil {
		err = appdata.WriteFileAtomic(path, raw, 0o600)
	}
	if err != nil {
		errreport.Capture(fmt.Errorf("save %s: %w", filepath.Base(path), err))
	}
}

func applyAppearance(c *ui.Context) {
	c.SetTheme(appearanceTheme(c))
}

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
		s.Status = fmt.Sprintf("Copied %d layer(s)", n)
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
	markup := []byte(s.SelectionHTML())
	err := mygo.Clipboard.Write(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, markup),
		transfer.Bytes(transfer.HTML, markup),
	)))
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

func (s *canvas) clipboardString() (string, int, error) {
	p := clipPayload{Type: clipType, Directory: s.Doc.Dir()}
	var nodes []*ble.Node
	for _, e := range s.SelectionNodes() {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return "", 0, errors.New("nothing to copy")
	}
	for _, n := range nodes {
		raw, err := json.Marshal(n)
		if err != nil {
			return "", 0, err
		}
		p.Nodes = append(p.Nodes, raw)
	}
	defs, vars, imports, themes := s.Doc.ClipboardDeps(nodes)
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

func (cv *canvas) editCommand(c *ui.Context, name string) bool {
	for i := range commands {
		if cmd := &commands[i]; cmd.id == name && cmd.run != nil {
			cmd.run(cv, c)
			return true
		}
	}
	return false
}

func (s *canvas) pasteAtSelection(c *ui.Context) {
	if sel := s.SelectionNodes(); len(sel) == 1 {
		if _, _, ok := s.slotTarget(sel[0]); ok {
			s.pasteIntoSlot(c.Services().ReadClipboard())
			return
		}
	}
	s.paste(c, false)
}

// paste inserts clipboard nodes under the current container; replace
// first deletes the selection and puts the new nodes at its spot.
// image files and raw PNG/SVG clipboard data import as layers.
// Paste runs from input, between frames, where c itself no longer reads the
// clipboard; its window's Services do.
func (s *canvas) paste(c *ui.Context, replace bool) {
	clip := c.Services()
	if files, err := clip.ReadClipboardData(transfer.FileList, transfer.URIList).Files(); err == nil && len(files) > 0 {
		for _, f := range files {
			s.ImportPath(f)
		}
		return
	}
	if data, err := clip.ReadClipboardData(transfer.PNG).Read(transfer.PNG); err == nil && len(data) > 0 {
		tmp, err := os.CreateTemp("", "blueline-paste-*.png")
		if err == nil {
			tmp.Write(data)
			tmp.Close()
			defer os.Remove(tmp.Name())
			if err := s.importImage(tmp.Name(), imagePlacement{scale: 1, maxDim: 800, name: "Pasted image"}); err != nil {
				s.Status = err.Error()
			}
			return
		}
	}
	s.pasteRaw(clip.ReadClipboard(), replace)
}

// pasteRaw pastes a serialized clipPayload string; SVG markup on the
// clipboard (Figma, browsers) imports as editable layers.
func (s *canvas) pasteRaw(raw string, replace bool) {
	if strings.HasPrefix(strings.TrimSpace(raw), "<svg") {
		if err := s.ImportSVGString(raw, "clipboard.svg"); err != nil {
			s.Status = err.Error()
		}
		return
	}
	var p clipPayload
	if json.Unmarshal([]byte(raw), &p) != nil || p.Type != clipType || len(p.Nodes) == 0 {
		s.Status = "Nothing to paste"
		return
	}
	var newNodes []*ble.Node
	var parent *ble.Node
	idx := -1
	var replaceNodes []*ble.Node
	if replace {
		for _, e := range s.SelectionNodes() {
			if n := s.DocNode(e); n != nil {
				replaceNodes = append(replaceNodes, n)
			}
		}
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
		notes, err := d.MergeClipDefs(defNodes, p.Vars, parsed, p.Imports, p.Themes, p.Directory)
		if err != nil {
			return err
		}
		if len(notes) > 0 {
			s.Status = strings.Join(notes, "; ")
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
	s.WS.EditSimple("Align "+kind, func(d *ble.Document) {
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
	})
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
	s.WS.EditSimple("Distribute", func(d *ble.Document) {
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
	})
}

func (s *canvas) sortSelAxis(list []*ble.Expanded, horizontal bool) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0; j-- {
			ba, bb := s.layout().Boxes[list[j-1]], s.layout().Boxes[list[j]]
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

func (s *canvas) flip(horizontal bool) {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return
	}
	key := "flipX"
	if !horizontal {
		key = "flipY"
	}
	s.WS.EditSimple("Flip", func(d *ble.Document) {
		for _, e := range sel {
			cur, _ := d.EvalBool(e.Node, key, s.Doc.ThemeAt(e))
			s.setProp(e, key, !cur)
		}
	})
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
	sel := s.SelectionNodes()
	var nodes []*ble.Node
	for _, e := range sel {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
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
	s.WS.EditSimple("Layout", func(d *ble.Document) {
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
	})
}

func (cv *canvas) beginRotate(pt P) {
	b, ok := cv.SelBox()
	if !ok {
		return
	}
	g := &gesture{
		kind: gestRotate, start: cv.toDoc(pt),
		baseBox: map[string]ble.Rect{}, basePos: map[string]P{},
		rotCenter: P{b.X + b.W/2, b.Y + b.H/2},
		rotStart:  map[string]float64{}, rotPos: map[string]P{},
	}
	if nodes := cv.SelectionNodes(); len(nodes) == 1 {
		// a rotated node turns about the middle of its drawn shape
		if q, ok := cv.quadOf(nodes[0]); ok {
			g.rotCenter = P{(q[0].X + q[2].X) / 2, (q[0].Y + q[2].Y) / 2}
		}
	}
	for _, e := range cv.SelectionNodes() {
		if bb, ok := cv.layout().Boxes[e]; ok {
			id := e.Path()
			g.baseBox[id] = bb
			g.rotPos[id] = P{bb.X, bb.Y}
			if n := cv.DocNode(e); n != nil {
				r, _ := cv.Doc.EvalNum(n, "rotation", cv.Doc.ThemeAt(e))
				g.rotStart[id] = r
			}
		}
	}
	cv.WS.BeginGesture()
	cv.drag = g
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
	s.WS.EditSimple("Rotate", func(d *ble.Document) {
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
	})
}

// shortcutReference is the in-app shortcut help (⌘? / ? button).
const shortcutReference = `Tools       V select · H pan · K scale · F frame · R rect · O ellipse · T text · N note · C comment · L line
Canvas      Space/middle-drag pan · ⌘scroll zoom · ⇧scroll pan-X · ⌘+/−/0 zoom · ⇧1 fit · ⇧2 fit sel · hold Z click/drag zoom in · Z⌥click zoom out
Select      click a screen, then the elements inside it · ⌘click deepest · ⇧click add · marquee · Enter children · ⇧Enter parent · Esc exit/clear · ⌘A all
Scale       K, then drag a handle: size, strokes, effects, radii and text scale together · ⌥ from centre
Edit        ⌘C/X/V copy/cut/paste · ⌘⇧R paste-replace · ⌘⇧C copy as PNG · ⌘⌥C copy as HTML · ⌘⇧I capture window (macOS) · ⌘D duplicate · ⌫/Del delete
Arrange     ⌘G/⌘⇧G group · ⌘⌥G frame · [ ] reorder · ⇧A/⇧⌥A flex · ⇧H/⇧V flip · ⌥WASD align · ⌥H/V center
Text        ⌘B bold · ⌘I italic · ⌘⇧, . size · ⌘⌥, . weight · ⌥, . letter spacing · ⌥⇧, . line height
Component   ⌘⌥K create · ⌘⌥X detach · ⌥⇧R replace inside instance
View        ⌘' pixel grid · ⌘⇧' snap-pixel · arrows nudge (⇧ = big) · ⌘⇧B browser · ⌘1–9 project
Layers      click select · double-click rename · eye hide · drag reparent · right-click menu (also on the canvas)
Undo        ⌘Z undo · ⌘⇧Z/⌘Y redo`
