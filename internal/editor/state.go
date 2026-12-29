package editor

// state.go is how the editor's plain Go state reaches mygo's retained views.
//
// The editor keeps its state in ordinary fields (the canvas, the session, the
// panels' structs). A view runs once, so what it shows is bound to
// revision: one signal that every change of that state bumps. A binding
// reads it through live and runs again when it changes; elements that do not
// bind to it never update.
//
// changed is called for you after each input event the window sees (see
// observeChanges). Call it yourself where no input leads to the change: in a
// timer, in a handler of an overlay that is not built with popover or
// renderMenu and does not pass its panel to observeChanges, and after a
// goroutine's work, which runs in update (inBackground with onWindow or
// onContext does both).

import (
	"blueline/internal/ble"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// revision counts the changes of the editor's state. Read it in bindings
// through live, never directly in a view's body.
var revision = ui.NewSignal(0)

// changed tells the views that the editor's state changed. Call it on the
// main thread: in a handler, a Watch's apply or something posted to it.
func changed() {
	revision.Update(func(n int) int { return n + 1 })
	if !pointerHeld {
		rebuild.Update(func(n int) int { return n + 1 })
	}
}

// rebuild is what rebuilt remounts on. It follows revision except while a
// pointer is held: a remount between the press and the release of a click
// would drop the pressed element before it sees the release.
var (
	rebuild     = ui.NewSignal(0)
	pointerHeld bool
)

// update runs fn on the main thread from any goroutine, as win.Update does,
// and then tells the views. A nil win runs it at once, as a test without a
// window does.
func update(win *mygo.Window, fn func()) {
	run := func() {
		fn()
		changed()
	}
	if win == nil {
		run()
		return
	}
	win.Update(run)
}

// onWindow posts to win's UI thread through update.
func onWindow(win *mygo.Window) func(func()) {
	return func(fn func()) { update(win, fn) }
}

// onContext posts to c's UI thread and then tells the views, as update does
// for a window. Views tested without a window post through their tester's
// context.
func onContext(c *ui.Context) func(func()) {
	return func(fn func()) {
		c.Post(func() {
			fn()
			changed()
		})
	}
}

// inBackground runs work on a goroutine of its own and reports a panic in it
// as name's. The function work returns, unless nil, runs through post on the
// UI thread: onWindow, onContext, or a canvas's runOnMain. post may be nil
// when work always returns nil.
func inBackground(post func(func()), name string, work func() (done func())) {
	go func() {
		defer errorreport.RecoverAndRepanicWithTags(name, "editor")
		if done := work(); done != nil {
			post(done)
		}
	}()
}

// live makes a binding of read, which runs again when the editor changed. Give
// it to anything that takes a function of a value: ui.Text, ui.Show,
// ui.DynamicOn's key, a style attribute (s.Background, s.Width...).
func live[T any](read func() T) func() T {
	return func() T {
		revision.Get()
		return read()
	}
}

// rebuilt makes what build makes anew each time the editor changes. It
// remounts its elements, so they lose the focus and text being typed: use it
// only for content without inputs or scroll offsets of its own, and prefer
// ui.Show, ui.For and ui.DynamicOn with a key that rarely changes.
func rebuilt(build func()) {
	ui.Dynamic(func() {
		rebuild.Get()
		build()
	})
}

// bound returns a signal two-way bound to state that lives outside signals, as
// a field of the editor or a preference: pass it to an input in place of the
// pointer the input took. Writes of the input call set and then changed;
// changes of the field made elsewhere reach the signal. Make it where the
// input is made (in a view or in a component's body).
func bound[T comparable](get func() T, set func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(get())
	ui.Watch(live(get), func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if v != get() {
			set(v)
			changed()
		}
	})
	return sig
}

// observeChanges makes el call changed after every input the window or an
// overlay shows it: presses, keys, typed text and menu commands. The state the
// handlers of the input change reaches the views through it. The same input,
// and scrolls, break off a double press of Shift, as do presses in popups
// opened from el: those are inside or outside it, but not observed.
func observeChanges(el ui.Element) ui.Element {
	c := ui.Current()
	return el.OnScroll(func(ui.ScrollEvent) bool {
		shiftTaps.cancel()
		return false
	}).OnPressInside(shiftTaps.cancel).OnPressOutside(shiftTaps.cancel).ObserveInput(func(ev ui.InputEvent) {
		pointerHeld = ev.Kind == ui.InputPointerDown
		shiftTaps.observe(ev)
		c.Post(changed)
	})
}

// inWindow is the root a window gives its content: the appearance chosen in
// Settings, the background and the observation of input that tells the views
// of changes.
func inWindow(prefs *prefs, content func()) func() {
	return func() {
		applyAppearance(prefs.Appearance)
		root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(palette.bg))
		root.Children(content)
		observeChanges(root)
	}
}

// popover is ui.Popover whose panel tells the views of what happens in it.
func popover(anchor ui.Element, open *ui.Signal[bool], build func(panel ui.Element), place ...ui.Placement) {
	ui.Popover(anchor, open, func(panel ui.Element) {
		observeChanges(panel)
		build(panel)
	}, place...)
}

// pref binds an input to field, one of prefs, which are saved as the input
// changes it.
func pref[T comparable](prefs *prefs, field *T) *ui.Signal[T] {
	return bound(func() T { return *field }, func(v T) {
		*field = v
		prefs.save()
	})
}

// act wraps what a menu item or a handler of an overlay does, so that the views
// hear of what it changed.
func act(fn func()) func() {
	return func() {
		fn()
		changed()
	}
}

// current returns a function that finds the layer at e's path as the design
// has it now. Layout and undo make new layers: what a view builds once holds the
// function, not e.
func (a *editorApp) current(e *ble.Expanded) func() *ble.Expanded {
	path := e.Path()
	return func() *ble.Expanded { return a.cv.FindPath(path) }
}

// fresh is the layer at e's path as the design has it now, or e itself while it
// has none. Resolve a layer with it where a view is made again, as a
// ui.DynamicOn's build, since e may come from before an edit.
func (a *editorApp) fresh(e *ble.Expanded) *ble.Expanded {
	if cur := a.cv.FindPath(e.Path()); cur != nil {
		return cur
	}
	return e
}
