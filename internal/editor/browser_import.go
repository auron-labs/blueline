package editor

// browser_import.go imports the browser pane's page, or one element picked
// in it, as layers in the active design. The page is untrusted and has no
// way to call the app, so the app reads everything through script it runs in
// the page: capturing the DOM, and polling the pick overlay for a click.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const pickPollInterval = 150 * time.Millisecond

// importPageContent captures in the background, keeping keep items of each
// long repeated list (0 for all), then imports on the UI thread at the spot
// place returns then. done runs on the UI thread with the outcome.
func (a *editorApp) importPageContent(page *mygo.Page, rootExpr string, isPage bool, keep int, place func() (x, y float64), done func(error)) {
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.importPageContent", "editor")
		capture, err := toolhost.CaptureDOM(page, rootExpr, isPage, keep)
		update(a.win, func() {
			if err == nil {
				start := time.Now()
				x, y := place()
				var imported session.DOMImport
				imported, err = a.cv.ImportDOMCapture(capture, x, y)
				toolhost.LogPerf("import %dms on the UI thread, %d layers", time.Since(start).Milliseconds(), imported.Summary.Layers)
			}
			done(err)
		})
	}()
}

// importFromPane imports what rootExpr evaluates to in the pane's page. When
// that holds long repeated lists, the pane first asks how many items of each
// to keep. done runs on the UI thread with the outcome, nil when cancelled.
func (a *editorApp) importFromPane(page *mygo.Page, rootExpr string, isPage bool, done func(error)) {
	b := &a.browser
	b.importing, b.notice = true, ""
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.importFromPane", "editor")
		lists, err := toolhost.FindRepeats(page, rootExpr)
		update(a.win, func() {
			switch {
			case err != nil:
				done(err)
			case len(lists) == 0:
				a.importPageContent(page, rootExpr, isPage, 0, a.cv.FreeSpot, done)
			default:
				b.repeats = &repeatChoice{
					lists: lists, keep: repeatKeepLabel(toolhost.DefaultKeepRepeats),
					importWith: func(keep int) { a.importPageContent(page, rootExpr, isPage, keep, a.cv.FreeSpot, done) },
					cancel:     func() { done(nil) },
				}
			}
		})
	}()
}

func (a *editorApp) importBrowserPage() {
	if a.browser.importing {
		return
	}
	a.importFromPane(a.browser.view.Page(), "document.documentElement", true, a.browser.importDone)
}

func (b *browserPane) importDone(err error) {
	b.importing = false
	if err != nil {
		b.notice = err.Error()
	}
}

// repeatChoice is what the pane asks before importing content with long
// repeated lists: how many items of each to keep.
type repeatChoice struct {
	lists []toolhost.Repeat
	keep  string // the chosen repeatKeepOptions entry
	// importWith imports keeping keep items of each list, 0 for all of them;
	// cancel gives the import up.
	importWith func(keep int)
	cancel     func()
}

var repeatKeepCounts = []int{10, 20, 50, 100}

func repeatKeepLabel(n int) string { return fmt.Sprintf("First %d", n) }

// summary names the tallest list and how many others there are.
func (r *repeatChoice) summary() string {
	tallest := slices.MaxFunc(r.lists, func(a, b toolhost.Repeat) int { return cmp.Compare(a.Height, b.Height) })
	msg := fmt.Sprintf("%s repeats %s times, about %s px tall.", tallest.Name, groupDigits(tallest.Count), groupDigits(int(tallest.Height)))
	switch more := len(r.lists) - 1; more {
	case 0:
	case 1:
		msg += " 1 more list repeats too."
	default:
		msg += fmt.Sprintf(" %d more lists repeat too.", more)
	}
	return msg
}

// groupDigits writes n with thousands separators.
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// repeatChoiceBar asks how many items of each long repeated list to import.
func (a *editorApp) repeatChoiceBar(p chromePalette) {
	b := &a.browser
	r := b.repeats
	options := make([]string, len(repeatKeepCounts))
	for i, n := range repeatKeepCounts {
		options[i] = repeatKeepLabel(n)
	}
	choose := func(keep int) {
		b.repeats = nil
		if keep < 0 {
			r.cancel()
			return
		}
		r.importWith(keep)
	}
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.GapY(8), style.Padding(8, 12), style.Align(style.Center), style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(6)).Children(func() {
		components.Text(r.summary()).Style(style.FontSize(12), style.TextColor(p.text), style.Grow(1), style.MinWidth(200))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Select(bound(func() string { return r.keep }, func(v string) { r.keep = v }), options).Key("browser-repeat-keep").Label("Keep").Style(style.Width(130), style.MinWidth(0), style.Height(30), style.Background(p.bg))
			components.Button("Import", components.ButtonPrimary).Key("browser-repeat-import").Style(style.Height(28), style.Padding(0, 16)).
				OnClick(func() { choose(repeatKeepCounts[slices.Index(options, r.keep)]) })
			components.Button("Import all", components.ButtonSecondary).Key("browser-repeat-all").Style(style.Height(28), style.Padding(0, 16)).
				OnClick(func() { choose(0) })
			components.Button("Cancel", components.ButtonGhost).Key("browser-repeat-cancel").Style(style.Height(28), style.Padding(0, 12)).
				OnClick(func() { choose(-1) })
		})
	})
}

func (a *editorApp) importNodePage(page *mygo.Page, origin *ble.Expanded) {
	x, y := 0.0, 0.0
	if box, ok := a.cv.layout().Boxes[origin]; ok {
		x, y = box.X+box.W+40, box.Y
	}
	a.importPageContent(page, "document.documentElement", true, toolhost.DefaultKeepRepeats,
		func() (float64, float64) { return x, y },
		func(err error) {
			if err != nil {
				a.cv.Status = err.Error()
			}
		})
}

// shotModes are the screenshot choices; the last is an element picked in the
// page.
var shotModes = []string{"Visible area", "Full page", "Picked element"}

// screenshotBrowser adds a screenshot of what the chosen mode covers to the
// design as an image layer.
func (a *editorApp) screenshotBrowser() {
	b := &a.browser
	switch b.shotMode {
	case "Picked element":
		a.startPick(true)
		return
	case "Full page":
		a.screenshotPage(toolhost.ShotPage, "document.documentElement")
	default:
		a.screenshotPage(toolhost.ShotVisible, "")
	}
}

// screenshotPage captures in the background, then places the image on the UI
// thread.
func (a *editorApp) screenshotPage(scope toolhost.ShotScope, rootExpr string) {
	b := &a.browser
	b.importing, b.notice = true, ""
	page := a.panePage()
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.screenshotPage", "editor")
		shot, err := page.Capture(context.Background(), scope, rootExpr)
		update(a.win, func() { b.importDone(a.placeShot(shot, err)) })
	}()
}

func (a *editorApp) placeShot(shot toolhost.PageShot, err error) error {
	if err != nil {
		return err
	}
	x, y := a.cv.FreeSpot()
	_, err = a.cv.AddScreenshot(shot.PNG, shot.Width, shot.Height, x, y, shot.URL)
	return err
}

// startPick starts picking an element in the page, to import as layers or
// (forShot) to capture as an image, or cancels the pick in progress.
func (a *editorApp) startPick(forShot bool) {
	b := &a.browser
	if b.picking {
		a.cancelPick()
		return
	}
	if b.importing {
		return
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	token := "__blueline_" + hex.EncodeToString(id[:])
	ctx, cancel := context.WithCancel(context.Background())
	b.picking, b.pickForShot, b.pickToken, b.stopPick, b.notice = true, forShot, token, cancel, ""
	page := b.view.Page()
	b.view.Focus() // so Escape reaches the page
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.startPick", "editor")
		picked, err := pickElement(ctx, page, token)
		if !picked {
			update(a.win, func() { a.endPick(token, err) })
			return
		}
		if forShot {
			shot, err := a.panePage().Capture(context.WithoutCancel(ctx), toolhost.ShotElement, fmt.Sprintf("window[%q].el", token))
			forgetPick(page, token)
			update(a.win, func() { a.endPick(token, a.placeShot(shot, err)) }) //nolint:contextcheck // runs on the UI thread; the pick's ctx cannot cross
			return
		}
		update(a.win, func() { //nolint:contextcheck // runs on the UI thread; the pick's ctx cannot cross
			if b.pickToken != token || !b.picking {
				go forgetPick(page, token)
				return
			}
			b.picking = false
			a.importFromPane(page, fmt.Sprintf("window[%q].el", token), false, func(err error) {
				go forgetPick(page, token)
				b.importDone(err)
			})
		})
	}()
}

func (a *editorApp) cancelPick() {
	b := &a.browser
	if !b.picking {
		return
	}
	b.stopPick()
	b.picking = false
}

// endPick records the outcome of the pick token, unless a newer pick or a
// cancel has replaced it.
func (a *editorApp) endPick(token string, err error) {
	b := &a.browser
	if b.pickToken != token || !b.picking {
		return
	}
	b.picking = false
	if err != nil {
		b.notice = err.Error()
	}
}

// pickElement installs the pick overlay and polls it until the person clicks
// an element (true), cancels, or the page changes under it. ctx ends the
// pick from the app's side.
func pickElement(ctx context.Context, page *mygo.Page, token string) (picked bool, err error) {
	if _, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%q)", toolhost.DOMPickScript(), token)); err != nil {
		return false, fmt.Errorf("could not start picking: %w", err)
	}
	ticker := time.NewTicker(pickPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			forgetPick(page, token)
			return false, nil
		case <-ticker.C:
		}
		state, err := mygo.EvalAs[string](page, fmt.Sprintf("(window[%q] && window[%q].state) || ''", token, token))
		switch {
		case err != nil || state == "":
			return false, errors.New("the page changed before an element was picked")
		case state == "picked":
			return true, nil
		case state == "cancelled":
			return false, nil
		}
	}
}

func forgetPick(page *mygo.Page, token string) {
	_, _ = page.Eval(fmt.Sprintf("if (window[%q]) { window[%q].cancel(); delete window[%q]; }", token, token, token))
}
