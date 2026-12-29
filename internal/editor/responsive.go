package editor

// Previewing breakpoints. The size a screen is shown at is view state, and an
// edit made while a breakpoint shows is written as that breakpoint's override,
// so it never reaches the desktop design.

import (
	"blueline/internal/ble"
	"slices"
)

const (
	instanceSizesStatus = "Layers inside a component look the same at every size. Switch to Desktop to change this."
	everySizeStatus     = "Changed at every size"
)

// screenOf is the top-level layer e is in.
func screenOf(e *ble.Expanded) *ble.Expanded {
	for e.Parent != nil {
		e = e.Parent
	}
	return e
}

// breakpointOf is the breakpoint e's screen is shown at.
func (cv *canvas) breakpointOf(e *ble.Expanded) (ble.Breakpoint, bool) {
	return cv.Doc.ActiveBreakpoint(screenOf(e).Node.ID)
}

// previewed reports whether e's screen is shown at a size other than its own.
func (cv *canvas) previewed(e *ble.Expanded) bool {
	_, ok := cv.Doc.View(screenOf(e).Node.ID)
	return ok
}

// breakpointLayer is e's layer when a breakpoint can override it: a layer of
// the design, not one inside an instance or made by a script.
func (cv *canvas) breakpointLayer(e *ble.Expanded) *ble.Node {
	if n := cv.DocNode(e); n != nil && cv.Doc.FindLocal(n.ID) == n {
		return n
	}
	return nil
}

// showBreakpoint shows the screen at the breakpoint's preview size, or as
// designed when breakpoint is "".
func (cv *canvas) showBreakpoint(screenID, breakpoint string) {
	// Path points are edited on the desktop design only.
	if cv.pathEdit.active() {
		cv.exitPathEdit()
	}
	cv.Doc.SetView(screenID, ble.Viewport{Breakpoint: breakpoint})
	cv.InvalidateLayout()
}

// showWidth shows the previewed screen width wide, keeping the height it is
// shown at.
func (cv *canvas) showWidth(screenID string, width float64) {
	view, ok := cv.Doc.View(screenID)
	if !ok {
		return
	}
	cv.Doc.SetView(screenID, ble.Viewport{Width: width, Height: view.Height})
	cv.InvalidateLayout()
}

// setPreviewed is setProp for a property of a layer whose screen is shown at
// another size, and reports whether it dealt with the write. key is one a
// breakpoint can override.
func (cv *canvas) setPreviewed(e *ble.Expanded, key string, v any) bool {
	screen := screenOf(e)
	id := screen.Node.ID
	if e == screen {
		switch key {
		case "x", "y", "enabled":
			// Where the screen sits and whether it shows are the same at every size.
			return false
		case "width":
			if w, ok := ble.Number(v); ok && w > 0 {
				cv.showWidth(id, w)
			}
			return true
		}
	}
	bp, ok := cv.Doc.ActiveBreakpoint(id)
	if !ok {
		return false
	}
	n := cv.breakpointLayer(e)
	if n == nil {
		cv.Status = instanceSizesStatus
		return true
	}
	// Clearing the position at a breakpoint puts the layer back in the flow,
	// which removing the override would not do for an absolute layer.
	if v == nil && key == "layoutPosition" {
		v = "auto"
	}
	cv.showError(cv.Doc.SetBreakpointOverride(n.ID, bp.ID, key, v))
	return true
}

// sharedAcrossSizes says, after a change to which layers there are, that it
// was made at every size. nodes are layers it touched.
func (cv *canvas) sharedAcrossSizes(status string, nodes ...*ble.Node) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		for n.Parent() != nil {
			n = n.Parent()
		}
		if _, ok := cv.Doc.ActiveBreakpoint(n.ID); ok {
			cv.Status = status
			return
		}
	}
}

// desktopOnly refuses an action that would rewrite the desktop design while a
// selected layer's screen shows a breakpoint, and says why.
func (cv *canvas) desktopOnly(action string, layers ...*ble.Expanded) bool {
	for _, e := range layers {
		if cv.previewed(e) {
			cv.Status = "Switch to Desktop to " + action + "."
			return true
		}
	}
	return false
}

// resizePreviewed writes a resize of e, on a previewed screen, to box. Only
// what the handle moves is written, so that dragging one edge does not override
// the other axis. A side of the screen itself changes the width it is previewed
// at, and leaves the screen where it sits.
func (cv *canvas) resizePreviewed(e *ble.Expanded, handle int, box ble.Rect) {
	widens, heightens := handle != 1 && handle != 5, handle != 3 && handle != 7
	if e.Parent == nil {
		if widens {
			cv.setProp(e, "width", box.W)
		} else {
			cv.setProp(e, "height", box.H)
		}
		return
	}
	if !cv.inFlow(e) {
		o := cv.parentOrigin(e)
		if handle == 0 || handle == 6 || handle == 7 {
			cv.setProp(e, "x", box.X-o.X)
		}
		if handle <= 2 {
			cv.setProp(e, "y", box.Y-o.Y)
		}
	}
	if widens {
		cv.setProp(e, "width", box.W)
	}
	if heightens {
		cv.setProp(e, "height", box.H)
	}
}

// siblingIndex is e's place among its parent's layers, in the order shown.
func (cv *canvas) siblingIndex(e *ble.Expanded) int {
	if _, ok := cv.breakpointOf(e); ok && e.Parent != nil {
		return slices.Index(shownChildIDs(e.Parent), e.Node.ID)
	}
	return cv.DocNode(e).Index()
}

// shownChildIDs are e's layers in the order shown.
func shownChildIDs(e *ble.Expanded) []string {
	children := e.Node.Children()
	ids := make([]string, len(children))
	for i, c := range children {
		ids[i] = c.ID
	}
	return ids
}

// moveChild moves the id at from to to.
func moveChild(ids []string, from, to int) []string {
	id := ids[from]
	return slices.Insert(slices.Delete(ids, from, from+1), to, id)
}

// stepChildren moves each of the moving ids one place forward (dir 1) or back
// (dir -1), stopping behind one that is moving too.
func stepChildren(ids []string, moving map[string]bool, dir int) []string {
	for i := range ids {
		if dir > 0 {
			i = len(ids) - 1 - i
		}
		if to := i + dir; moving[ids[i]] && to >= 0 && to < len(ids) && !moving[ids[to]] {
			ids[i], ids[to] = ids[to], ids[i]
		}
	}
	return ids
}

// orderAtBreakpoint orders parent's layers as ids at the breakpoint. It runs
// inside an edit.
func (cv *canvas) orderAtBreakpoint(parent *ble.Expanded, bp ble.Breakpoint, ids []string) {
	if slices.Equal(ids, shownChildIDs(parent)) {
		return
	}
	n := cv.breakpointLayer(parent)
	if n == nil {
		cv.Status = instanceSizesStatus
		return
	}
	order := make([]any, len(ids))
	for i, id := range ids {
		order[i] = id
	}
	cv.showError(cv.Doc.SetBreakpointOverride(n.ID, bp.ID, ble.ChildOrder, order))
}

// screenOverrides are the overrides of the screens among nodes as nodes of
// their own, so that what they use is copied and renamed with the layers'.
// screens is by screen id; store writes back what was renamed.
func screenOverrides(screens map[string]*ble.ResponsiveScreen, nodes []*ble.Node) (overrides []*ble.Node, store func()) {
	var stores []func() bool
	for _, n := range nodes {
		if screen := screens[n.ID]; screen != nil {
			list, write := screen.OverrideNodes(n)
			overrides, stores = append(overrides, list...), append(stores, write)
		}
	}
	return overrides, func() {
		for _, write := range stores {
			write()
		}
	}
}
