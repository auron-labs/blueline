package editor

// browser_pane.go is the standalone browser: a pane of the editor window
// that slides in over the canvas and inspector, holding a web view with a URL
// bar, history buttons, device presets and zoom. It needs no browser node, so
// the user can open their running app (localhost included) and bring it into
// the design.

import (
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// browserPane is a window's browser. The web view is created on first open
// and kept, page and history included, while the pane is closed.
type browserPane struct {
	open   bool
	view   *mygo.WebView
	addr   string  // text of the URL field
	title  string  // the page's <title>
	device string  // label of the chosen device preset
	zoom   float64 // the chosen zoom, 0 for Fit
	// applied is the zoom factor the page has; areaW and areaH are the room
	// the last frame gave the page, which Fit and "Fit pane" size it from.
	applied      float64
	areaW, areaH float32
	notice       string // why the last load or navigation did not happen
	// pending is the address last typed, until a page or a failure answers;
	// failed is the address whose load failed, which the engine then shows
	// as its error page.
	pending, failed string
	// importing is set while a page capture runs; picking while the page
	// waits for the person to click an element. pickToken names the pick
	// and stopPick ends it.
	importing, picking bool
	pickToken          string
	// repeats, while set, asks how much of the long repeated lists in the
	// content being imported to keep.
	repeats *repeatChoice
	// shotMode is the chosen kind of screenshot; pickForShot is set while
	// the pick in progress is for a screenshot rather than an import.
	shotMode    string
	pickForShot bool
	stopPick    context.CancelFunc
	// load is the load an agent waits for, settled by the page's events.
	load *agentLoad
	// preview stands in for the web view where none can run (the
	// development harness): the page's address and what to draw for it.
	preview *browserPreview
}

type browserPreview struct {
	url         string
	back, fwd   bool
	drawContent func(c *ui.Context)
}

func (p *browserPreview) history() (back, fwd bool) {
	if p == nil {
		return false, false
	}
	return p.back, p.fwd
}

// pageURL is the address of the page shown.
func (b *browserPane) pageURL() string {
	if b.view == nil {
		return b.preview.url
	}
	return b.view.Page().URL()
}

// agentLoad is an agent's load-page waiting for its page. The page's events
// settle it, on the UI thread: a failure at any time, a finish once the
// navigation has committed (a finish before that belongs to the page it
// replaces, such as the blank page a new view starts on).
type agentLoad struct {
	done      chan error
	committed bool
}

func (b *browserPane) settleLoad(err error) {
	if b.load != nil {
		b.load.done <- err
		b.load = nil
	}
}

func (a *editorApp) toggleBrowser() {
	b := &a.browser
	if b.open {
		a.cancelPick()
		b.open = false
		return
	}
	if err := a.showBrowser(); err != nil {
		a.cv.Status = "Could not open the browser: " + err.Error()
	}
}

// showBrowser opens the pane, creating its web view the first time.
func (a *editorApp) showBrowser() error {
	b := &a.browser
	if b.view == nil && b.preview == nil {
		if err := a.createBrowserView(); err != nil {
			return err
		}
	}
	b.open = true
	return nil
}

func (a *editorApp) createBrowserView() error {
	if a.win == nil {
		return errors.New("the editor window is not ready")
	}
	b := &a.browser
	view, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: browserPageOptions})
	if err != nil {
		return fmt.Errorf("create browser webview: %w", err)
	}
	b.view = view
	b.device = browserDevices[0].Label()
	b.applied = 1
	b.shotMode = shotModes[0]
	page := view.Page()
	// Page events arrive from the web engine; Update moves the state
	// change onto the UI and redraws.
	page.OnDidNavigate(func(url string) {
		a.win.Update(func() {
			if url == "about:blank" {
				// The start page, or what the engine shows when a load
				// ends without a page (a refused connection): nothing
				// reports that as a failure.
				if b.pending != "" {
					b.notice = "Could not load " + b.pending + "."
					b.pending = ""
				}
				return
			}
			if b.load != nil {
				b.load.committed = true
			}
			// The new page's title, if it has one, follows.
			b.addr, b.pending, b.title = url, "", ""
			if url != b.failed {
				b.notice = ""
			}
		})
	})
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		a.win.Update(func() {
			b.failed, b.pending = e.URL, ""
			b.notice = "Could not load " + e.URL + ". " + e.Description
			b.settleLoad(errors.New(b.notice))
		})
	})
	page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		a.win.Update(func() { b.title = e.Title })
	})
	page.OnDidFinishLoad(func() {
		a.win.Update(func() {
			if b.load != nil && b.load.committed {
				b.settleLoad(nil)
			}
		})
	})
	guardBrowserPage(page, func(blocked string) {
		a.win.Update(func() {
			b.notice = "Blocked navigation to " + blocked
			b.settleLoad(errors.New(b.notice))
		})
	})
	return nil
}

func (a *editorApp) loadBrowserAddress() {
	b := &a.browser
	u, err := toolhost.NormalizeBrowserURL(b.addr)
	if err != nil {
		b.notice = err.Error()
		return
	}
	b.notice, b.failed, b.pending = "", "", u
	b.addr = u
	if err := b.view.Page().LoadURL(u); err != nil {
		b.notice = err.Error()
	}
}

// closeBrowserOnEscape ends a pick in progress, as the caption says, and
// otherwise closes the pane.
func (a *editorApp) closeBrowserOnEscape() {
	if a.browser.picking {
		a.cancelPick()
		return
	}
	a.toggleBrowser()
}

// browserSlide is how long the pane takes to slide in or out.
const browserSlide = 220 * time.Millisecond

func (a *editorApp) browserPane(c *ui.Context) {
	b := &a.browser
	p := appPalette(c)
	device := browserDeviceByLabel(b.device)
	view := device.view(b.zoom, b.areaW, b.areaH)
	if b.view != nil && view.zoom != b.applied {
		b.view.Page().SetZoomFactor(view.zoom)
		b.applied = view.zoom
	}
	// The work area clips the shadow, so it shows only while the pane slides in.
	pane := ui.Column(c.Key("browser-pane")).Absolute().Fill().ZIndex(1).Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 0, 1).
		Shadow(-12, 0, 32, 0, ui.RGBA(0, 0, 0, .4)).
		Transition(ui.ElementTransition{
			Position: true, Duration: browserSlide,
			Enter: &ui.Motion{XPercent: 100, Opacity: 1}, Exit: &ui.Motion{XPercent: 100, Opacity: 1},
		})
	if c.Shortcut(0, ui.KeyEscape) {
		a.closeBrowserOnEscape()
		return
	}
	pane.Children(func() {
		a.browserNavigation(c, p)
		a.browserTools(c, p, device)
		a.browserViewport(c, p, view)
	})
}

func (a *editorApp) browserNavigation(c *ui.Context, p chromePalette) {
	b := &a.browser
	canBack, canForward := b.preview.history()
	var page *mygo.Page
	if b.view != nil {
		page = b.view.Page()
		canBack, canForward = page.CanGoBack(), page.CanGoForward()
	}
	// A mouse's back and forward buttons arrive as these keys. The harness
	// stand-in has no page to step.
	if page != nil {
		c.OnWindowShortcut(0, ui.KeyBack, func() {
			if canBack {
				page.GoBack()
			}
		})
		c.OnWindowShortcut(0, ui.KeyForward, func() {
			if canForward {
				page.GoForward()
			}
		})
	}
	ui.Row(c).FillWidth().Padding(8, 12).Gap(4).AlignItems(ui.Center).Children(func() {
		outlinedIconButton(c, p, lucide.ArrowLeft(), "Back").Disabled(!canBack).OnClick(func() { page.GoBack() })
		outlinedIconButton(c, p, lucide.ArrowRight(), "Forward").Disabled(!canForward).OnClick(func() { page.GoForward() })
		outlinedIconButton(c, p, lucide.RotateCw(), "Reload").OnClick(func() { page.Reload() })
		icon, tint := lucide.Globe(), p.muted
		if strings.HasPrefix(b.pageURL(), "https://") {
			icon, tint = lucide.Lock(), p.success
		}
		field := ui.TextInputBase(c.Key("browser-url"), &b.addr).Label("Web address").Placeholder("localhost:3000").
			Grow(1).MinWidth(0).Height(30).Padding(0, 8, 0, 30).Radius(6).Background(p.raised).FontSize(14).OnSubmit(a.loadBrowserAddress)
		border := p.border
		if field.Focused() {
			border = p.accent
		}
		field.Border(1, border).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.Icon(icon, ui.Rect{X: r.X + 9, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, tint)
		})
		outlinedIconButton(c, p, lucide.X(), "Close browser").MarginStart(4).OnClick(a.toggleBrowser)
	})
}

// browserTools sizes the page, and brings it, an element of it or a
// screenshot of it into the active design.
func (a *editorApp) browserTools(c *ui.Context, p chromePalette, device browserDevice) {
	b := &a.browser
	loaded := b.pageURL() != "" && b.pageURL() != "about:blank"
	ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Wrap().GapY(8).Justify(ui.SpaceBetween).AlignItems(ui.Center).
		Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			devices := make([]string, len(browserDevices))
			for i, d := range browserDevices {
				devices[i] = d.Label()
			}
			ui.Select(c.Key("browser-device"), &b.device, devices).Label("Device").Width(180).Height(30).Background(p.bg)
			zooms := make([]string, len(browserZoomLevels))
			for i, z := range browserZoomLevels {
				zooms[i] = browserZoomLabel(z)
				if z == 0 {
					zooms[i] = "Fit · " + browserZoomLabel(device.view(0, b.areaW, b.areaH).zoom)
				}
			}
			zoom := zooms[slices.Index(browserZoomLevels, b.zoom)]
			ui.Select(c.Key("browser-zoom"), &zoom, zooms).Label("Zoom").Width(110).MinWidth(0).Height(30).Background(p.bg).OnChange(func() {
				b.zoom = browserZoomLevels[slices.Index(zooms, zoom)]
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			pick := "Pick element"
			if b.picking {
				pick = "Cancel pick"
			}
			components.Button(c.Key("browser-pick"), pick, components.ButtonSecondary).Height(28).Padding(0, 16).
				Disabled(!loaded || b.importing).OnClick(func() { a.startPick(false) })
			ui.Select(c.Key("browser-shot-mode"), &b.shotMode, shotModes).Label("Screenshot of").Width(120).MinWidth(0).Height(30).Background(p.bg)
			components.Button(c.Key("browser-shot"), "Screenshot", components.ButtonSecondary).Height(28).Padding(0, 16).
				Disabled(!loaded || b.importing || b.picking).OnClick(a.screenshotBrowser)
			components.Button(c.Key("browser-import-page"), "Import page", components.ButtonPrimary).Height(28).Padding(0, 16).
				Disabled(!loaded || b.importing || b.picking).OnClick(a.importBrowserPage)
		})
	})
}

// browserViewport shows the page at its view's size, centred in a scrolling
// stage, above a caption naming the page and its size.
func (a *editorApp) browserViewport(c *ui.Context, p chromePalette, view browserView) {
	b := &a.browser
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Background(p.canvas).Padding(24).Gap(8).Children(func() {
		stage := ui.ScrollBoth(c.Key("browser-stage")).Grow(1).FillWidth().MinHeight(0)
		// The page's 1px border is inside its element's size.
		r := stage.LayoutBounds()
		if w, h := max(0, r.W-2), max(0, r.H-2); w != b.areaW || h != b.areaH {
			b.areaW, b.areaH = w, h
			c.Invalidate()
		}
		stage.Children(func() {
			if b.areaW == 0 {
				return // sized once the stage has been laid out
			}
			w, h := view.size()
			ui.Column(c).MinWidth(r.W).AlignItems(ui.Center).Children(func() {
				if b.view == nil {
					ui.Column(c).Size(w+2, h+2).Background(p.bg).Border(1, p.border).Radius(4).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .25)).
						Children(func() { b.preview.drawContent(c) })
					return
				}
				ui.WebView(c, b.view).Size(w+2, h+2).Border(1, p.border).Radius(4).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .25))
			})
		})
		if b.repeats != nil {
			a.repeatChoiceBar(c, p)
		}
		ui.Row(c).FillWidth().Gap(16).Children(func() {
			status, tint := browserPageCaption(b.pageURL(), b.title), p.muted
			switch {
			case b.notice != "":
				status, tint = b.notice, c.Theme().Danger
			case b.picking:
				status = "Click an element. Esc cancels."
			case b.importing && b.repeats == nil:
				status = "Working…"
			}
			components.Text(c, status).Wrap().FontSize(12).TextColor(tint).Grow(1).MinWidth(0)
			components.Text(c, view.String()).SingleLine().FontSize(12).TextColor(p.muted)
		})
	})
}

func (a *editorApp) openBrowser() (toolhost.BrowserPage, error) {
	if err := a.showBrowser(); err != nil {
		return nil, err
	}
	a.win.Invalidate()
	return a.panePage(), nil
}

func (a *editorApp) panePage() panePage {
	return panePage{Page: a.browser.view.Page(), view: a.browser.view, app: a}
}

// panePage is the pane's page, with a load that waits for the page and a
// capture of what it shows.
type panePage struct {
	*mygo.Page
	view *mygo.WebView
	app  *editorApp
}

// EvalContext runs code in the page, reporting a script that threw as the
// tool host's error type.
func (p panePage) EvalContext(ctx context.Context, code string) (any, error) {
	v, err := p.Page.EvalContext(ctx, code)
	var thrown *mygo.EvalError
	if errors.As(err, &thrown) {
		return v, &toolhost.PageScriptError{Message: thrown.Message}
	}
	return v, err //nolint:wrapcheck // the page's other errors pass through as they are
}

func (p panePage) Capture(ctx context.Context, scope toolhost.ShotScope, rootExpr string) (toolhost.PageShot, error) {
	return capturePage(ctx, p, p.view.CapturePage, scope, rootExpr)
}

// Load starts the load on the UI thread and waits for the page's events to
// settle it.
func (p panePage) Load(ctx context.Context, address string) error {
	b := &p.app.browser
	done := make(chan error, 1)
	p.app.win.Update(func() {
		b.settleLoad(errors.New("another load replaced this one"))
		b.load = &agentLoad{done: done}
		b.notice, b.failed, b.pending, b.addr = "", "", address, address
		if err := p.LoadURL(address); err != nil {
			b.settleLoad(err)
		}
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		p.app.win.Update(func() {
			if b.load != nil && b.load.done == done {
				b.load = nil
			}
		})
		return fmt.Errorf("timed out waiting for %s to load", address)
	}
}
