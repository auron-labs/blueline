package editor

// browser_import.go imports the browser pane's page, or one element picked
// in it, as layers in the active design. The page is untrusted and has no
// way to call the app, so the app reads everything through script it runs in
// the page: capturing the DOM, and polling the pick overlay for a click.

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

//go:embed dom_capture.js
var domCaptureJS string

//go:embed dom_pick.js
var domPickJS string

const (
	domCaptureTimeout = 30 * time.Second
	pickPollInterval  = 150 * time.Millisecond
)

// pageScripts is what reading a page needs of it: running script in it.
type pageScripts interface {
	EvalContext(ctx context.Context, code string) (any, error)
}

// captureDOM reads the element rootExpr evaluates to in the page, or the
// whole page, and gathers its images. It blocks, so callers keep it off the
// UI thread.
func captureDOM(page pageScripts, rootExpr string, isPage bool) (*domCapture, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s, %t)", domCaptureJS, rootExpr, isPage))
	if err != nil {
		return nil, fmt.Errorf("page capture: %w", err)
	}
	text, ok := raw.(string)
	if !ok {
		return nil, errors.New("page capture: the page returned nothing")
	}
	return prepareDOMCapture([]byte(text))
}

// importPageContent captures in the background, then imports on the UI
// thread at the spot place returns then. done runs on the UI thread with the
// outcome.
func (a *editorApp) importPageContent(page *mygo.Page, rootExpr string, isPage bool, place func() (x, y float64), done func(error)) {
	go func() {
		defer errreport.Recover()
		capture, err := captureDOM(page, rootExpr, isPage)
		a.win.Update(func() {
			if err == nil {
				x, y := place()
				_, err = a.sess.importDOMCapture(capture, x, y)
			}
			done(err)
		})
	}()
}

// importBrowserPage imports the whole page shown in the pane.
func (a *editorApp) importBrowserPage() {
	b := &a.browser
	if b.importing {
		return
	}
	b.importing, b.notice = true, ""
	a.importPageContent(b.view.Page(), "document.documentElement", true, a.sess.freeSpot, b.importDone)
}

func (b *browserPane) importDone(err error) {
	b.importing = false
	if err != nil {
		b.notice = err.Error()
	}
}

// importNodePage imports a browser node's live page beside the node.
func (a *editorApp) importNodePage(page *mygo.Page, origin *pen.Expanded) {
	x, y := 0.0, 0.0
	if box, ok := a.sess.boxes[origin]; ok {
		x, y = box.X+box.W+40, box.Y
	}
	a.importPageContent(page, "document.documentElement", true,
		func() (float64, float64) { return x, y },
		func(err error) {
			if err != nil {
				a.sess.status = err.Error()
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
		a.screenshotPage(shotPage, "document.documentElement")
	default:
		a.screenshotPage(shotVisible, "")
	}
}

// screenshotPage captures in the background, then places the image on the UI
// thread.
func (a *editorApp) screenshotPage(scope shotScope, rootExpr string) {
	b := &a.browser
	b.importing, b.notice = true, ""
	page := a.panePage()
	go func() {
		defer errreport.Recover()
		shot, err := page.Capture(context.Background(), scope, rootExpr)
		a.win.Update(func() { b.importDone(a.placeShot(shot, err)) })
	}()
}

// placeShot adds a captured image beside the design's content.
func (a *editorApp) placeShot(shot pageShot, err error) error {
	if err != nil {
		return err
	}
	x, y := a.sess.freeSpot()
	_, err = a.sess.addScreenshot(shot, x, y)
	return err
}

// togglePick starts picking an element in the page to import, or cancels the
// pick.
func (a *editorApp) togglePick() { a.startPick(false) }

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
	token := "__penpoc_" + hex.EncodeToString(id[:])
	ctx, cancel := context.WithCancel(context.Background())
	b.picking, b.pickForShot, b.pickToken, b.stopPick, b.notice = true, forShot, token, cancel, ""
	page := b.view.Page()
	b.view.Focus() // so Escape reaches the page
	go func() {
		defer errreport.Recover()
		picked, err := pickElement(ctx, page, token)
		if !picked {
			a.win.Update(func() { a.endPick(token, err) })
			return
		}
		if forShot {
			shot, err := a.panePage().Capture(context.Background(), shotElement, fmt.Sprintf("window[%q].el", token))
			forgetPick(page, token)
			a.win.Update(func() { a.endPick(token, a.placeShot(shot, err)) })
			return
		}
		capture, err := captureDOM(page, fmt.Sprintf("window[%q].el", token), false)
		forgetPick(page, token)
		a.win.Update(func() {
			if err == nil {
				x, y := a.sess.freeSpot()
				_, err = a.sess.importDOMCapture(capture, x, y)
			}
			a.endPick(token, err)
		})
	}()
}

// cancelPick ends the pick in progress and removes its highlight.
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
	if _, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%q)", domPickJS, token)); err != nil {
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
			return false, errors.New("The page changed before an element was picked.")
		case state == "picked":
			return true, nil
		case state == "cancelled":
			return false, nil
		}
	}
}

// forgetPick removes the highlight and the page-side record of a pick.
func forgetPick(page *mygo.Page, token string) {
	_, _ = page.Eval(fmt.Sprintf("if (window[%q]) { window[%q].cancel(); delete window[%q]; }", token, token, token))
}
