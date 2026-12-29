package ble

// responsive.go: breakpoints, which adapt a screen to other widths. A screen's
// layer tree is its desktop design; a breakpoint holds only the properties it
// changes on individual layers, and layout applies them without rewriting the
// layers.

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ResponsiveScreen is the breakpoints of one screen, a top-level frame.
type ResponsiveScreen struct {
	Breakpoints []Breakpoint `json:"breakpoints"`
}

// Breakpoint applies to widths of MaxWidth and below, and is designed and
// previewed at PreviewWidth by PreviewHeight.
type Breakpoint struct {
	ID            string  `json:"id"`
	Name          string  `json:"name,omitempty"`
	MaxWidth      float64 `json:"maxWidth"`
	PreviewWidth  float64 `json:"previewWidth"`
	PreviewHeight float64 `json:"previewHeight"`
	// Overrides are the properties the breakpoint changes, by layer id.
	Overrides map[string]map[string]any `json:"overrides,omitempty"`
}

// ChildOrder is the override property that orders a layer's children: their
// ids, first to last. Children it leaves out follow in their own order.
const ChildOrder = "childOrder"

// breakpointProperties are what a breakpoint can override.
var breakpointProperties = []string{
	"enabled",
	"layout", "width", "height", "gap", "padding", "justifyContent", "alignItems",
	"x", "y", "layoutPosition",
	"fontFamily", "fontSize", "fontWeight", "fontStyle", "letterSpacing", "lineHeight",
	"textAlign", "textAlignVertical", "textGrowth", "underline", "strikethrough",
	ChildOrder,
}

// screenOnlyFixed are the properties of a screen's own frame that a
// breakpoint cannot override: the width it is shown at is its width, and it
// has no parent to be placed or hidden in.
var screenOnlyFixed = []string{"enabled", "width", "x", "y"}

// Viewport is the size a screen is shown at. A Height of 0 keeps the frame's
// own. With a Breakpoint and no Width, the screen takes that breakpoint's
// preview size as it now stands, and its own size once the breakpoint is gone.
// All shows its other sizes beside it too (see rows.go), and the rest of the
// Viewport is then the size being edited.
type Viewport struct {
	Width, Height float64
	Breakpoint    string
	All           bool
}

// viewport is the size the screen with these breakpoints is shown at instead
// of its own, if any.
func (d *Document) viewport(screenID string, list []Breakpoint) (Viewport, bool) {
	view, ok := d.FrameViewports[screenID]
	if !ok || view.Width > 0 {
		return view, ok
	}
	i := slices.IndexFunc(list, func(b Breakpoint) bool { return b.ID == view.Breakpoint })
	if i < 0 {
		return Viewport{}, false
	}
	view.Width, view.Height = list[i].PreviewWidth, list[i].PreviewHeight
	return view, true
}

// View is the size the screen is shown at instead of its own, if any.
func (d *Document) View(screenID string) (Viewport, bool) {
	if len(d.FrameViewports) == 0 {
		return Viewport{}, false
	}
	return d.viewport(screenID, d.Breakpoints(screenID))
}

// SetView shows the screen at view instead of its own size, or as designed when
// view is zero. Like ShowScreen, it changes only how the document is laid out.
func (d *Document) SetView(screenID string, view Viewport) {
	if view == (Viewport{}) {
		delete(d.FrameViewports, screenID)
	} else {
		if d.FrameViewports == nil {
			d.FrameViewports = map[string]Viewport{}
		}
		d.FrameViewports[screenID] = view
	}
	d.touch()
}

// ActiveBreakpoint is the narrowest breakpoint that applies at the size the
// screen is shown at. It reports false while the screen shows its own design.
func (d *Document) ActiveBreakpoint(screenID string) (Breakpoint, bool) {
	if len(d.FrameViewports) == 0 {
		return Breakpoint{}, false
	}
	list := d.Breakpoints(screenID)
	view, ok := d.viewport(screenID, list)
	if !ok {
		return Breakpoint{}, false
	}
	for _, b := range slices.Backward(list) {
		if b.MaxWidth >= view.Width {
			return b, true
		}
	}
	return Breakpoint{}, false
}

// Overridable reports whether a breakpoint can override property on some layer.
func Overridable(property string) bool { return slices.Contains(breakpointProperties, property) }

// Responsive returns a copy of the screen's breakpoints and their overrides,
// or nil when it has none.
func (d *Document) Responsive(screenID string) *ResponsiveScreen {
	if screen := d.responsive()[screenID]; screen != nil {
		return screen.clone()
	}
	return nil
}

// SetResponsive replaces the screen's breakpoints and their overrides. It is
// meant to run inside an edit, which validates the result.
func (d *Document) SetResponsive(screenID string, screen *ResponsiveScreen) {
	d.setScreen(screenID, screen)
}

// ReIDScreen gives n, a copy of a layer, fresh ids and returns screen, the
// breakpoints of the screen it is copied from or nil, following them.
func ReIDScreen(n *Node, newID func(prefix string) string, screen *ResponsiveScreen) *ResponsiveScreen {
	var layers []*Node
	var ids []string
	n.Each(func(c *Node) bool {
		layers, ids = append(layers, c), append(ids, c.ID)
		return true
	})
	n.ReID(newID)
	if screen == nil {
		return nil
	}
	renamed := make(map[string]string, len(layers))
	for i, c := range layers {
		renamed[ids[i]] = c.ID
	}
	return screen.renamed(func(id string) string {
		if to, ok := renamed[id]; ok {
			return to
		}
		return id
	})
}

// renamed is a copy of s with the layers its overrides name renamed by name.
func (s *ResponsiveScreen) renamed(name func(string) string) *ResponsiveScreen {
	out := s.clone()
	for i, b := range out.Breakpoints {
		if b.Overrides == nil {
			continue
		}
		overrides := make(map[string]map[string]any, len(b.Overrides))
		for layerID, props := range b.Overrides {
			if ids, ok := childOrder(props[ChildOrder]); ok {
				list := make([]any, len(ids))
				for j, id := range ids {
					list[j] = name(id)
				}
				props[ChildOrder] = list
			}
			overrides[name(layerID)] = props
		}
		out.Breakpoints[i].Overrides = overrides
	}
	return out
}

// OverrideNodes is each layer's overrides at each breakpoint as a detached node
// under that layer of the screen frame, so that what reads or rewrites the
// values of layers reaches overrides too. store writes back into s what was set
// on the nodes and reports whether anything was.
func (s *ResponsiveScreen) OverrideNodes(frame *Node) (nodes []*Node, store func() bool) {
	layers := map[string]*Node{}
	frame.Each(func(n *Node) bool {
		layers[n.ID] = n
		return true
	})
	return s.overrideNodes(layers)
}

func (s *ResponsiveScreen) overrideNodes(layers map[string]*Node) (nodes []*Node, store func() bool) {
	var stores []func() bool
	for _, b := range s.Breakpoints {
		for _, layerID := range sortedKeys(b.Overrides) {
			layer := layers[layerID]
			if layer == nil {
				continue
			}
			props := b.Overrides[layerID]
			n := &Node{ID: layer.ID, Type: layer.Type, props: maps.Clone(props), parent: layer}
			nodes = append(nodes, n)
			stores = append(stores, func() bool {
				if sameValue(props, n.props) {
					return false
				}
				b.Overrides[layerID] = n.props
				return true
			})
		}
	}
	return nodes, func() (changed bool) {
		for _, store := range stores {
			changed = store() || changed
		}
		return changed
	}
}

func (d *Document) responsive() map[string]*ResponsiveScreen {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.Responsive
}

// Breakpoints returns a copy of the screen's breakpoints, widest first.
func (d *Document) Breakpoints(screenID string) []Breakpoint {
	screen := d.responsive()[screenID]
	if screen == nil {
		return nil
	}
	out := screen.clone().Breakpoints
	slices.SortStableFunc(out, func(a, b Breakpoint) int { return cmp.Compare(b.MaxWidth, a.MaxWidth) })
	return out
}

// screenFrame returns the top-level frame with id, or an error saying why it is
// not one.
func (d *Document) screenFrame(id string) (*Node, error) {
	n := d.FindLocal(id)
	switch {
	case n == nil:
		return nil, fmt.Errorf("screen %q: no such layer", id)
	case n.parent != nil || n.Type != "frame":
		return nil, fmt.Errorf("screen %q is not a top-level frame", id)
	}
	return n, nil
}

// ShowScreen shows the screen at a breakpoint's preview size, or width wide
// when breakpoint is "". It changes how the document is laid out, not what it
// holds.
func (d *Document) ShowScreen(screenID, breakpoint string, width float64) error {
	if _, err := d.screenFrame(screenID); err != nil {
		return err
	}
	if breakpoint != "" && width != 0 {
		return errors.New("give a breakpoint or a width, not both")
	}
	view := Viewport{Width: width}
	if breakpoint != "" {
		list := d.Breakpoints(screenID)
		i := slices.IndexFunc(list, func(b Breakpoint) bool { return b.ID == breakpoint })
		if i < 0 {
			return noBreakpoint(screenID, breakpoint, list)
		}
		view = Viewport{Width: list[i].PreviewWidth, Height: list[i].PreviewHeight}
	}
	if !finite(view.Width) || view.Width <= 0 {
		return errors.New("width must be a number greater than 0")
	}
	if d.FrameViewports == nil {
		d.FrameViewports = map[string]Viewport{}
	}
	d.FrameViewports[screenID] = view
	d.touch()
	return nil
}

func noBreakpoint(screenID, id string, list []Breakpoint) error {
	if len(list) == 0 {
		return fmt.Errorf("screen %q has no breakpoints", screenID)
	}
	ids := make([]string, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	return fmt.Errorf("screen %q has no breakpoint %q (has %s)", screenID, id, strings.Join(ids, ", "))
}

func (s *ResponsiveScreen) clone() *ResponsiveScreen {
	out := &ResponsiveScreen{Breakpoints: slices.Clone(s.Breakpoints)}
	for i, b := range out.Breakpoints {
		if b.Overrides == nil {
			continue
		}
		overrides := make(map[string]map[string]any, len(b.Overrides))
		for layer, props := range b.Overrides {
			overrides[layer] = CloneValue(props).(map[string]any)
		}
		out.Breakpoints[i].Overrides = overrides
	}
	return out
}

// setScreen stores the screen's breakpoints, dropping the section when it has
// none left. Documents share these maps until one of them changes its own.
func (d *Document) setScreen(screenID string, screen *ResponsiveScreen) {
	d.EnsureBlueline()
	all := maps.Clone(d.Blueline.Responsive)
	if all == nil {
		all = map[string]*ResponsiveScreen{}
	}
	if screen == nil || len(screen.Breakpoints) == 0 {
		delete(all, screenID)
	} else {
		all[screenID] = screen
	}
	if len(all) == 0 {
		all = nil
	}
	d.Blueline.Responsive = all
	d.touch()
}

// SetBreakpoint adds a breakpoint to the screen, or changes the size and name
// of the one with its id, keeping that one's overrides. It is meant to run
// inside an edit, which validates the result.
func (d *Document) SetBreakpoint(screenID string, b Breakpoint) error {
	if _, err := d.screenFrame(screenID); err != nil {
		return err
	}
	screen := &ResponsiveScreen{}
	if old := d.responsive()[screenID]; old != nil {
		screen = old.clone()
	}
	i := slices.IndexFunc(screen.Breakpoints, func(o Breakpoint) bool { return o.ID == b.ID })
	if i < 0 {
		screen.Breakpoints = append(screen.Breakpoints, b)
	} else {
		b.Overrides = screen.Breakpoints[i].Overrides
		screen.Breakpoints[i] = b
	}
	d.setScreen(screenID, screen)
	return nil
}

// RemoveBreakpoint removes the screen's breakpoint id and its overrides, and
// reports whether there was one.
func (d *Document) RemoveBreakpoint(screenID, id string) bool {
	old := d.responsive()[screenID]
	if old == nil {
		return false
	}
	screen := old.clone()
	n := len(screen.Breakpoints)
	screen.Breakpoints = slices.DeleteFunc(screen.Breakpoints, func(b Breakpoint) bool { return b.ID == id })
	if len(screen.Breakpoints) == n {
		return false
	}
	d.setScreen(screenID, screen)
	return true
}

// SetBreakpointOverride overrides property of the layer at the breakpoint of
// the layer's screen. A nil value removes the override, so the layer inherits
// again. It is meant to run inside an edit.
func (d *Document) SetBreakpointOverride(layerID, breakpoint, property string, value any) error {
	n := d.FindLocal(layerID)
	if n == nil {
		return fmt.Errorf("no layer %q: breakpoints override layers of the design, not the layers inside an instance", layerID)
	}
	screenID := n.layer().ID
	if _, err := d.screenFrame(screenID); err != nil {
		return err
	}
	list := d.Breakpoints(screenID)
	if !slices.ContainsFunc(list, func(b Breakpoint) bool { return b.ID == breakpoint }) {
		return noBreakpoint(screenID, breakpoint, list)
	}
	if err := checkOverrideProperty(n, property); err != nil {
		return err
	}
	if value != nil {
		if err := checkOverrideValue(n, property, value); err != nil {
			return err
		}
	}
	screen := d.responsive()[screenID].clone()
	i := slices.IndexFunc(screen.Breakpoints, func(b Breakpoint) bool { return b.ID == breakpoint })
	b := &screen.Breakpoints[i]
	props := b.Overrides[layerID]
	if value == nil {
		if _, ok := props[property]; !ok {
			return nil
		}
		delete(props, property)
		if len(props) == 0 {
			delete(b.Overrides, layerID)
		}
	} else {
		if b.Overrides == nil {
			b.Overrides = map[string]map[string]any{}
		}
		if props == nil {
			props = map[string]any{}
			b.Overrides[layerID] = props
		}
		props[property] = CloneValue(value)
	}
	d.setScreen(screenID, screen)
	return nil
}

// checkOverrideProperty rejects a property a breakpoint cannot override on
// layer n.
func checkOverrideProperty(n *Node, property string) error {
	if !slices.Contains(breakpointProperties, property) {
		return fmt.Errorf("%q cannot be overridden at a breakpoint; the properties that can are %s", property, strings.Join(breakpointProperties, ", "))
	}
	if n.parent == nil && slices.Contains(screenOnlyFixed, property) {
		return fmt.Errorf("a screen's own %q cannot be overridden", property)
	}
	return nil
}

func checkOverrideValue(n *Node, property string, value any) error {
	if value == nil {
		return fmt.Errorf("%q cannot be null; leave it out to inherit the value", property)
	}
	if property != ChildOrder {
		return nil
	}
	ids, ok := childOrder(value)
	if !ok {
		return fmt.Errorf("%s must be a list of child ids", ChildOrder)
	}
	for i, id := range ids {
		if !slices.ContainsFunc(n.children, func(c *Node) bool { return c.ID == id }) {
			return fmt.Errorf("%s names %q, which is not a child of %q", ChildOrder, id, n.ID)
		}
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("%s names %q twice", ChildOrder, id)
		}
	}
	return nil
}

func childOrder(value any) ([]string, bool) {
	list, ok := value.([]any)
	if !ok {
		return nil, false
	}
	ids := make([]string, len(list))
	for i, v := range list {
		if ids[i], ok = v.(string); !ok {
			return nil, false
		}
	}
	return ids, true
}

// validateResponsive checks every screen's breakpoints against the layers,
// which ids holds by id.
func (d *Document) validateResponsive(ids map[string]*Node) error {
	all := d.responsive()
	for _, screenID := range sortedKeys(all) {
		frame := ids[screenID]
		if frame == nil {
			return fmt.Errorf("responsive: screen %q: no such layer", screenID)
		}
		if frame.parent != nil || frame.Type != "frame" {
			return fmt.Errorf("responsive: screen %q is not a top-level frame", screenID)
		}
		if all[screenID] == nil {
			return fmt.Errorf("responsive: screen %q is null", screenID)
		}
		if err := validateScreen(all[screenID], frame, ids); err != nil {
			return fmt.Errorf("responsive: screen %q: %w", screenID, err)
		}
	}
	return nil
}

func validateScreen(screen *ResponsiveScreen, frame *Node, ids map[string]*Node) error {
	seen := map[string]bool{}
	for _, b := range screen.Breakpoints {
		switch {
		case b.ID == "":
			return errors.New("a breakpoint has no id")
		case seen[b.ID]:
			return fmt.Errorf("duplicate breakpoint %q", b.ID)
		}
		seen[b.ID] = true
		for _, size := range [...]struct {
			name  string
			value float64
		}{{"maxWidth", b.MaxWidth}, {"previewWidth", b.PreviewWidth}, {"previewHeight", b.PreviewHeight}} {
			if !finite(size.value) || size.value <= 0 {
				return fmt.Errorf("breakpoint %q: %s must be greater than 0", b.ID, size.name)
			}
		}
		if b.PreviewWidth > b.MaxWidth {
			return fmt.Errorf("breakpoint %q: previewWidth %g is above its maxWidth %g", b.ID, b.PreviewWidth, b.MaxWidth)
		}
		for _, other := range screen.Breakpoints {
			if other.ID == b.ID {
				continue
			}
			if other.MaxWidth == b.MaxWidth {
				return fmt.Errorf("breakpoints %q and %q have the same maxWidth", b.ID, other.ID)
			}
			// The preview must show this breakpoint, not a narrower one too.
			if other.MaxWidth < b.MaxWidth && b.PreviewWidth <= other.MaxWidth {
				return fmt.Errorf("breakpoint %q: previewWidth %g is within the narrower breakpoint %q (maxWidth %g)", b.ID, b.PreviewWidth, other.ID, other.MaxWidth)
			}
		}
		for _, layerID := range sortedKeys(b.Overrides) {
			n := ids[layerID]
			if n == nil || n.layer() != frame {
				return fmt.Errorf("breakpoint %q overrides unknown layer %q", b.ID, layerID)
			}
			for _, property := range sortedKeys(b.Overrides[layerID]) {
				err := checkOverrideProperty(n, property)
				if err == nil {
					err = checkOverrideValue(n, property, b.Overrides[layerID][property])
				}
				if err != nil {
					return fmt.Errorf("breakpoint %q: layer %q: %w", b.ID, layerID, err)
				}
			}
		}
	}
	return nil
}

// pruneResponsive drops the overrides of layers that are no longer in their
// screen, and the definitions of screens that are no longer top-level frames.
func (d *Document) pruneResponsive() {
	all := d.responsive()
	for screenID := range all {
		frame, err := d.screenFrame(screenID)
		if err != nil {
			d.setScreen(screenID, nil)
			continue
		}
		layers := map[string]*Node{}
		frame.Each(func(n *Node) bool {
			layers[n.ID] = n
			return true
		})
		screen, changed := all[screenID].clone(), false
		for _, b := range screen.Breakpoints {
			for layerID, props := range b.Overrides {
				n := layers[layerID]
				if n == nil {
					delete(b.Overrides, layerID)
					changed = true
					continue
				}
				ids, ok := childOrder(props[ChildOrder])
				if !ok {
					continue
				}
				kept := []any{}
				for _, id := range ids {
					if c := layers[id]; c != nil && c.parent == n {
						kept = append(kept, id)
					}
				}
				if len(kept) == len(ids) {
					continue
				}
				changed = true
				if len(kept) > 0 {
					props[ChildOrder] = kept
					continue
				}
				delete(props, ChildOrder)
				if len(props) == 0 {
					delete(b.Overrides, layerID)
				}
			}
		}
		if changed {
			d.setScreen(screenID, screen)
		}
	}
}

// overrideNodes is ResponsiveScreen.OverrideNodes of every screen, each node
// in its layer's own mode. store writes back what was set on the nodes.
func (d *Document) overrideNodes() (nodes []*Node, store func()) {
	all := d.responsive()
	if len(all) == 0 {
		return nil, func() {}
	}
	layers := map[string]*Node{}
	d.EachNode(func(n *Node) bool {
		layers[n.ID] = n
		return true
	})
	var stores []func()
	for _, screenID := range sortedKeys(all) {
		screen := all[screenID].clone()
		list, changed := screen.overrideNodes(layers)
		nodes = append(nodes, list...)
		stores = append(stores, func() {
			if changed() {
				d.setScreen(screenID, screen)
			}
		})
	}
	return nodes, func() {
		for _, s := range stores {
			s()
		}
	}
}

// eachStyled calls fn on every layer, then on each layer's overrides at each
// breakpoint (see overrideNodes).
func (d *Document) eachStyled(fn func(n *Node)) {
	d.EachNode(func(n *Node) bool {
		fn(n)
		return true
	})
	nodes, store := d.overrideNodes()
	for _, n := range nodes {
		fn(n)
	}
	store()
}

// renameResponsive follows layers that are about to take new ids.
func (d *Document) renameResponsive(name func(string) string) {
	all := d.responsive()
	if len(all) == 0 {
		return
	}
	renamed := make(map[string]*ResponsiveScreen, len(all))
	for screenID, screen := range all {
		renamed[name(screenID)] = screen.renamed(name)
	}
	d.Blueline.Responsive = renamed
}

// responsiveLayout is what a layout applies of the document's breakpoints.
type responsiveLayout struct {
	// overrides are the properties layers have in the screens shown at another
	// size, by layer id.
	overrides map[string]map[string]any
	// hideable are the layers a breakpoint shows or hides. One that is hidden
	// takes no space, at every width.
	hideable map[string]bool
}

func (d *Document) responsiveLayout() responsiveLayout {
	var r responsiveLayout
	for _, screen := range d.responsive() {
		for _, b := range screen.Breakpoints {
			for layerID, props := range b.Overrides {
				if _, ok := props["enabled"]; !ok {
					continue
				}
				if r.hideable == nil {
					r.hideable = map[string]bool{}
				}
				r.hideable[layerID] = true
			}
		}
	}
	for screenID := range d.FrameViewports {
		list := d.Breakpoints(screenID)
		if view, ok := d.viewport(screenID, list); ok {
			r.apply(screenID, view, list)
		}
	}
	return r
}

// apply adds the screen shown at view: every breakpoint at or above its width,
// widest first, so a narrower one wins, then the size itself.
func (r *responsiveLayout) apply(screenID string, view Viewport, widestFirst []Breakpoint) {
	if r.overrides == nil {
		r.overrides = map[string]map[string]any{}
	}
	for _, b := range widestFirst {
		if b.MaxWidth < view.Width {
			continue
		}
		for layerID, props := range b.Overrides {
			if r.overrides[layerID] == nil {
				r.overrides[layerID] = map[string]any{}
			}
			maps.Copy(r.overrides[layerID], props)
		}
	}
	screen := r.overrides[screenID]
	if screen == nil {
		screen = map[string]any{}
		r.overrides[screenID] = screen
	}
	screen["width"] = view.Width
	if _, ok := screen["height"]; !ok && view.Height > 0 {
		screen["height"] = view.Height
	}
}

// overridden is n with props over its own, for layout: it stands where n does,
// and n is left as it is.
func (n *Node) overridden(props map[string]any) *Node {
	own := maps.Clone(n.props)
	if own == nil {
		own = map[string]any{}
	}
	maps.Copy(own, props)
	children := n.children
	if ids, ok := childOrder(own[ChildOrder]); ok {
		children = slices.Clone(children)
		at := func(c *Node) int {
			if i := slices.Index(ids, c.ID); i >= 0 {
				return i
			}
			return len(ids)
		}
		slices.SortStableFunc(children, func(a, b *Node) int { return cmp.Compare(at(a), at(b)) })
	}
	delete(own, ChildOrder)
	return &Node{ID: n.ID, Type: n.Type, props: own, children: children, parent: n.parent, doc: n.doc}
}
