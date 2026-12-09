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

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	drawContent func()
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
		update(a.win, func() {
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
		update(a.win, func() {
			b.failed, b.pending = e.URL, ""
			b.notice = "Could not load " + e.URL + ". " + e.Description
			b.settleLoad(errors.New(b.notice))
		})
	})
	page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		update(a.win, func() { b.title = e.Title })
	})
	page.OnDidFinishLoad(func() {
		update(a.win, func() {
			if b.load != nil && b.load.committed {
				b.settleLoad(nil)
			}
		})
	})
	guardBrowserPage(page, func(blocked string) {
		update(a.win, func() {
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

func (a *editorApp) browserPane() {
	b := &a.browser
	p := appPalette()
	device := func() browserDevice { return browserDeviceByLabel(b.device) }
	view := func() browserView { return device().view(b.zoom, b.areaW, b.areaH) }
	ui.Watch(live(func() float64 { return view().zoom }), func(zoom, _ float64) {
		if b.view != nil && zoom != b.applied {
			b.view.Page().SetZoomFactor(zoom)
			b.applied = zoom
		}
	})
	ui.Shortcut(0, ui.KeyEscape, act(a.closeBrowserOnEscape))
	// The work area clips the shadow, so it shows only while the pane slides in.
	slide := s.TranslatePercent(100, 0)
	ui.Column().Key("browser-pane").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.ZIndex(1), s.Background(p.panel), s.BorderWidth(1), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: -12, Y: 0, Blur: 32, Spread: 0, Color: s.RGBA(0, 0, 0, .4)}),
		s.Enter(slide), s.Exit(slide), ui.Animate(&ui.Transition{Position: true, Pose: true, Animation: ui.Animation{Duration: browserSlide}})).Children(func() {
		a.browserNavigation(p)
		a.browserTools(p, device)
		a.browserViewport(p, view)
	})
}

func (a *editorApp) browserNavigation(p chromePalette) {
	b := &a.browser
	canBack := func() bool {
		if b.view != nil {
			return b.view.Page().CanGoBack()
		}
		back, _ := b.preview.history()
		return back
	}
	canForward := func() bool {
		if b.view != nil {
			return b.view.Page().CanGoForward()
		}
		_, forward := b.preview.history()
		return forward
	}
	var page *mygo.Page
	if b.view != nil {
		page = b.view.Page()
	}
	// A mouse's back and forward buttons arrive as these keys. The harness
	// stand-in has no page to step.
	if page != nil {
		ui.Shortcut(0, ui.KeyBack, act(func() {
			if canBack() {
				page.GoBack()
			}
		}))
		ui.Shortcut(0, ui.KeyForward, act(func() {
			if canForward() {
				page.GoForward()
			}
		}))
	}
	addr := bound(func() string { return b.addr }, func(v string) { b.addr = v })
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(4), s.Align(s.Center)).Children(func() {
		outlinedIconButton(p, lucide.ArrowLeft(), "Back").Disabled(live(func() bool { return !canBack() })).OnClick(func() { page.GoBack() })
		outlinedIconButton(p, lucide.ArrowRight(), "Forward").Disabled(live(func() bool { return !canForward() })).OnClick(func() { page.GoForward() })
		outlinedIconButton(p, lucide.RotateCw(), "Reload").OnClick(func() { page.Reload() })
		field := ui.TextInputBase(addr).Placeholder("localhost:3000").
			OnSubmit(a.loadBrowserAddress).Key("browser-url").Label("Web address").
			Style(s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 8, 0, 30), s.Radius(6), s.Background(p.raised), s.FontSize(14),
				s.BorderWidth(1), s.BorderColor(p.border), s.FocusWithin(s.BorderColor(p.accent)))
		field.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			icon, tint := lucide.Globe(), p.muted
			if strings.HasPrefix(b.pageURL(), "https://") {
				icon, tint = lucide.Lock(), p.success
			}
			pt.Icon(icon, ui.Rect{X: r.X + 9, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, tint)
		})
		ui.Effect(func() {
			revision.Get()
			field.Repaint()
		})
		outlinedIconButton(p, lucide.X(), "Close browser").Style(s.MarginStart(4)).OnClick(a.toggleBrowser)
	})
}

// browserTools sizes the page, and brings it, an element of it or a
// screenshot of it into the active design.
func (a *editorApp) browserTools(p chromePalette, device func() browserDevice) {
	b := &a.browser
	loaded := func() bool { return b.pageURL() != "" && b.pageURL() != "about:blank" }
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 8, 12), s.Wrap(true), s.GapY(8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.BorderWidth(1), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			devices := make([]string, len(browserDevices))
			for i, d := range browserDevices {
				devices[i] = d.Label()
			}
			chosen := bound(func() string { return b.device }, func(v string) { b.device = v })
			ui.Select(chosen, devices).Key("browser-device").Label("Device").Style(s.Width(180), s.Height(30), s.Background(p.bg))
			zooms := func() []string {
				labels := make([]string, len(browserZoomLevels))
				for i, z := range browserZoomLevels {
					labels[i] = browserZoomLabel(z)
					if z == 0 {
						labels[i] = "Fit · " + browserZoomLabel(device().view(0, b.areaW, b.areaH).zoom)
					}
				}
				return labels
			}
			zoom := bound(func() string { return zooms()[slices.Index(browserZoomLevels, b.zoom)] }, func(v string) {
				b.zoom = browserZoomLevels[slices.Index(zooms(), v)]
			})
			ui.Select(zoom, live(zooms)).Key("browser-zoom").Label("Zoom").Style(s.Width(110), s.MinWidth(0), s.Height(30), s.Background(p.bg))
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(live(func() bool { return b.picking }), func(picking bool) {
				pick := "Pick element"
				if picking {
					pick = "Cancel pick"
				}
				components.Button(pick, components.ButtonSecondary).Key("browser-pick").Style(s.Height(28), s.Padding(0, 16)).
					Disabled(live(func() bool { return !loaded() || b.importing })).OnClick(func() { a.startPick(false) })
			})
			shotMode := bound(func() string { return b.shotMode }, func(v string) { b.shotMode = v })
			ui.Select(shotMode, shotModes).Key("browser-shot-mode").Label("Screenshot of").Style(s.Width(120), s.MinWidth(0), s.Height(30), s.Background(p.bg))
			components.Button("Screenshot", components.ButtonSecondary).Key("browser-shot").Style(s.Height(28), s.Padding(0, 16)).
				Disabled(live(func() bool { return !loaded() || b.importing || b.picking })).OnClick(a.screenshotBrowser)
			components.Button("Import page", components.ButtonPrimary).Key("browser-import-page").Style(s.Height(28), s.Padding(0, 16)).
				Disabled(live(func() bool { return !loaded() || b.importing || b.picking })).OnClick(a.importBrowserPage)
		})
	})
}

// browserViewport shows the page at its view's size, centred in a scrolling
// stage, above a caption naming the page and its size.
func (a *editorApp) browserViewport(p chromePalette, view func() browserView) {
	b := &a.browser
	shadow := s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: s.RGBA(0, 0, 0, .25)})
	pageWidth := live(func() float32 { w, _ := view().size(); return w + 2 })
	pageHeight := live(func() float32 { _, h := view().size(); return h + 2 })
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(p.canvas), s.Padding(24), s.Gap(8)).Children(func() {
		stage := ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Key("browser-stage")
		// The page's 1px border is inside its element's size.
		ui.Watch(stage.Size().Get, func(size, _ ui.Size) {
			if w, h := max(0, size.Width-2), max(0, size.Height-2); w != b.areaW || h != b.areaH {
				b.areaW, b.areaH = w, h
				changed()
			}
		})
		stage.Children(func() {
			// Sized once the stage has been laid out.
			ui.Show(live(func() bool { return b.areaW != 0 }), func() {
				ui.Column().Style(s.MinWidth(live(func() float32 { return b.areaW + 2 })), s.Align(s.Center)).Children(func() {
					ui.Show(live(func() bool { return b.view == nil }), func() {
						ui.Column().Style(s.Width(pageWidth), s.Height(pageHeight), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.border), s.Radius(4), shadow).
							Children(func() { b.preview.drawContent() })
					}, func() {
						ui.WebView(b.view).Style(s.Width(pageWidth), s.Height(pageHeight), s.BorderWidth(1), s.BorderColor(p.border), s.Radius(4), shadow)
					})
				})
			})
		})
		ui.Show(live(func() bool { return b.repeats != nil }), func() { a.repeatChoiceBar(p) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			status := func() (string, s.Color) {
				switch {
				case b.notice != "":
					return b.notice, s.Palette.Danger
				case b.picking:
					return "Click an element. Esc cancels.", p.muted
				case b.importing && b.repeats == nil:
					return "Working…", p.muted
				}
				return browserPageCaption(b.pageURL(), b.title), p.muted
			}
			ui.Text(live(func() string { text, _ := status(); return text })).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0),
				s.Dynamic(live(func() s.Attr { _, tint := status(); return s.TextColor(tint) })))
			ui.Text(live(func() string { return view().String() })).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted))
		})
	})
}

func (a *editorApp) openBrowser() (toolhost.BrowserPage, error) {
	if err := a.showBrowser(); err != nil {
		return nil, err
	}
	update(a.win, func() {})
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
	update(p.app.win, func() {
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
		update(p.app.win, func() {
			if b.load != nil && b.load.done == done {
				b.load = nil
			}
		})
		return fmt.Errorf("timed out waiting for %s to load", address)
	}
}
