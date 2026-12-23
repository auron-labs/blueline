package editor

// browser_pane.go is the standalone browser: a pane of the editor window
// that slides in over the canvas and inspector, holding a web view with a URL
// bar, history buttons, device presets and zoom. It needs no browser node, so
// the user can open their running app (localhost included) and bring it into
// the design.

import (
	"blueline/internal/pagecapture"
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
	timing          loadTimer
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

// startLoad shows address as the page being loaded and times its load.
func (b *browserPane) startLoad(address string) {
	b.notice, b.failed, b.pending, b.addr = "", "", address, address
	b.timing.begin(time.Now())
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
	// Not called for loads the app starts, which time themselves.
	page.OnWillNavigate(func(*mygo.NavigateEvent) {
		update(a.win, func() { b.timing.begin(time.Now()) })
	})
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
			b.timing.commit()
			b.addr, b.pending = url, ""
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
	page.OnDidFinishLoad(func() {
		update(a.win, func() {
			b.timing.finish(time.Now())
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
	u, err := pagecapture.NormalizeURL(b.addr)
	if err != nil {
		b.notice = err.Error()
		return
	}
	b.startLoad(u)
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
	p := palette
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
	ui.Column().Key("browser-pane").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.ZIndex(1), s.Background(p.bg), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: -12, Y: 0, Blur: 32, Spread: 0, Color: s.RGBA(0, 0, 0, .4)}),
		s.Enter(slide), s.Exit(slide), ui.Animate(&ui.Transition{Position: true, Pose: true, Animation: ui.Animation{Duration: browserSlide}})).Children(func() {
		a.browserNavigation(p)
		a.browserTools(p, device)
		a.browserViewport(p, view)
		a.browserStatus(p, view)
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
	// step times the page load a history button starts.
	step := func(start func()) {
		b.timing.begin(time.Now())
		start()
	}
	back := func() { step(page.GoBack) }
	forward := func() { step(page.GoForward) }
	// A mouse's back and forward buttons arrive as these keys. The harness
	// stand-in has no page to step.
	if page != nil {
		ui.Shortcut(0, ui.KeyBack, act(func() {
			if canBack() {
				back()
			}
		}))
		ui.Shortcut(0, ui.KeyForward, act(func() {
			if canForward() {
				forward()
			}
		}))
	}
	addr := bound(func() string { return b.addr }, func(v string) { b.addr = v })
	button := func(icon *ui.SVG, label string) ui.Element {
		return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.TextColor(p.muted))
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.NoShrink(true), s.Padding(0, 8), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
		button(lucide.ArrowLeft(), "Back").Disabled(live(func() bool { return !canBack() })).OnClick(back)
		button(lucide.ArrowRight(), "Forward").Disabled(live(func() bool { return !canForward() })).OnClick(forward)
		button(lucide.RotateCw(), "Reload").OnClick(func() { step(page.Reload) })
		field := ui.TextInputBase(addr).Placeholder("localhost:3000").
			OnSubmit(a.loadBrowserAddress).Key("browser-url").Label("Web address").
			Style(s.Grow(1), s.MinWidth(0), s.Height(28), s.Padding(0, 8, 0, 30), s.Radius(6), s.Background(p.raised), s.FontSize(13),
				s.BorderWidth(1), s.BorderColor(p.raised), s.FocusWithin(s.BorderColor(p.accent)))
		field.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			icon := lucide.Globe()
			if strings.HasPrefix(b.pageURL(), "https://") {
				icon = lucide.Lock()
			}
			pt.Icon(icon, ui.Rect{X: r.X + 9, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, p.tertiary)
			// At rest the address reads as its host, then its path muted;
			// with the focus the field shows the text being edited.
			if host, rest, ok := splitAddress(b.addr); ok && !field.Focused() {
				drawAddress(pt, r, p, host, rest)
			}
		})
		ui.Effect(func() {
			revision.Get()
			field.Repaint()
		})
		button(lucide.X(), "Close browser").OnClick(a.toggleBrowser)
	})
}

// drawAddress paints the address over the text of the field at r.
func drawAddress(pt *ui.Painter, r ui.Rect, p chromePalette, host, rest string) {
	// The field's own text runs on into its end padding, so the cover
	// reaches the border while the address stops short of it.
	cover := ui.Rect{X: r.X + 29, Y: r.Y + 1, W: r.W - 30, H: r.H - 2}
	text := cover
	text.W -= 7
	spans := []ui.Span{
		{Text: host, Style: s.Of(s.FontSize(13), s.Font("Inter"), s.TextColor(p.text))},
		{Text: rest, Style: s.Of(s.FontSize(13), s.Font("Inter"), s.TextColor(p.muted))},
	}
	pt.Fill(cover, p.raised, 0)
	pt.Clip(text, 0, func() {
		height := ui.ShapeRichText(spans, s.Attr{}, 0).Height
		pt.RichText(r.X+31, r.Y+(r.H-height)/2, 0, spans...)
	})
}

// toolbarButton is a 28pt button of the browser's toolbar, its icon before
// its name.
func toolbarButton(variant components.ButtonVariant, icon *ui.SVG, name func() string) ui.Element {
	button := components.Button("", variant).Label(name).Style(s.Height(28), s.Padding(0, 12), s.Radius(6))
	button.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			components.Icon(icon).Style(s.Width(14), s.Height(14))
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
		})
	})
	return button
}

// toolbarSelect is the look of a drop-down in the browser's toolbar, borderless
// until hovered.
func toolbarSelect(p chromePalette) s.Attr {
	return s.Of(s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Gap(6), s.Radius(6), s.FontSize(13), s.TextColor(p.muted),
		s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(p.raised)))
}

// browserTools sizes the page, and brings it, an element of it or a
// screenshot of it into the active design.
func (a *editorApp) browserTools(p chromePalette, device func() browserDevice) {
	b := &a.browser
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(8), s.Wrap(true), s.Gap(8), s.GapY(8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			devices := make([]string, len(browserDevices))
			for i, d := range browserDevices {
				devices[i] = d.Label()
			}
			chosen := bound(func() string { return b.device }, func(v string) { b.device = v })
			ui.Select(chosen, devices).Key("browser-device").Label("Device").Style(toolbarSelect(p), s.Padding(0, 8, 0, 28)).
				DrawOver(func(pt *ui.Painter, r ui.Rect) {
					pt.Icon(lucide.Monitor(), ui.Rect{X: r.X + 8, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, p.tertiary)
				})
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
			ui.Select(zoom, live(zooms)).Key("browser-zoom").Label("Zoom").Style(toolbarSelect(p))
		})
		a.browserImportTools(p)
	})
}

// browserImportTools are the toolbar's buttons that bring the page into the
// design.
func (a *editorApp) browserImportTools(p chromePalette) {
	b := &a.browser
	loaded := func() bool { return b.pageURL() != "" && b.pageURL() != "about:blank" }
	busy := live(func() bool { return !loaded() || b.importing || b.picking })
	picking := live(func() bool { return b.picking })
	named := func(name string) func() string { return func() string { return name } }
	// A pane too narrow for the three puts them on further lines.
	ui.Row().Style(s.Wrap(true), s.MinWidth(0), s.Gap(8), s.GapY(8), s.Align(s.Center)).Children(func() {
		toolbarButton(components.ButtonSecondary, lucide.SquareDashedMousePointer(), named("Pick element")).Key("browser-pick").
			Style(s.BorderWidth(1), s.BorderColor(p.strong), s.Background(s.Transparent), s.Hover(s.Background(p.raised)),
				s.When(picking, s.Background(p.subtle), s.BorderColor(p.accent), s.TextColor(p.accentText), s.Hover(s.Background(p.subtle)))).
			Checked(picking).
			Disabled(live(func() bool { return !loaded() || b.importing })).OnClick(func() { a.startPick(false) })
		ui.Row().Style(s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.strong)).Children(func() {
			toolbarButton(components.ButtonGhost, lucide.Camera(), named("Screenshot")).Key("browser-shot").Style(s.Height(26), s.Radius(5, 0, 0, 5)).
				Disabled(busy).OnClick(a.screenshotBrowser)
			ui.Box().Style(s.Width(1), s.Height(26), s.Background(p.strong))
			shotMode := bound(func() string { return b.shotMode }, func(v string) { b.shotMode = v })
			ui.Select(shotMode, shotModes).Key("browser-shot-mode").Label("Screenshot of").Style(toolbarSelect(p), s.Height(26), s.Radius(0, 5, 5, 0))
		})
		// The click in the page does the import while picking, so the button
		// only says what it will bring in.
		name := live(func() string {
			if b.picking && !b.pickForShot {
				return "Import element"
			}
			return "Import page"
		})
		toolbarButton(components.ButtonPrimary, lucide.Download(), name).Key("browser-import-page").
			Disabled(busy).OnClick(a.importBrowserPage)
	})
}

// browserViewport shows the page at its view's size, centred in a scrolling
// stage.
func (a *editorApp) browserViewport(p chromePalette, view func() browserView) {
	b := &a.browser
	shadow := s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: s.RGBA(0, 0, 0, .25)})
	pageWidth := live(func() float32 { w, _ := view().size(); return w + 2 })
	pageHeight := live(func() float32 { _, h := view().size(); return h + 2 })
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(p.canvas), s.Padding(12), s.Gap(8)).Children(func() {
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
	})
}

// browserStatus is the line under the page: what is happening or the page's
// host, then the page's size.
func (a *editorApp) browserStatus(p chromePalette, view func() browserView) {
	b := &a.browser
	status := func() (string, s.Color) {
		switch {
		case b.notice != "":
			return b.notice, s.Palette.Danger
		case b.picking && b.pickForShot:
			return "Click an element to screenshot it · Esc to stop picking", p.tertiary
		case b.picking:
			return "Click an element to import it as layers · Esc to stop picking", p.tertiary
		case b.importing && b.repeats == nil:
			return "Working…", p.tertiary
		}
		return browserPageCaption(b.pageURL(), b.timing.took), p.tertiary
	}
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(28), s.Padding(4, 12), s.Gap(8), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border)).Children(func() {
		ui.Text(live(func() string { text, _ := status(); return text })).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0),
			s.Dynamic(live(func() s.Attr { _, tint := status(); return s.TextColor(tint) })))
		ui.Text(live(func() string { return view().String() })).Style(s.SingleLine(true), s.FontSize(12), s.Font(monoFont), s.TextColor(p.tertiary))
	})
}

func (a *editorApp) openBrowser() (pagecapture.Page, error) {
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
// page capture's error type.
func (p panePage) EvalContext(ctx context.Context, code string) (any, error) {
	v, err := p.Page.EvalContext(ctx, code)
	if thrown, ok := errors.AsType[*mygo.EvalError](err); ok {
		return v, &pagecapture.ScriptError{Message: thrown.Message}
	}
	return v, err //nolint:wrapcheck // the page's other errors pass through as they are
}

func (p panePage) Capture(ctx context.Context, scope pagecapture.ShotScope, rootExpr string) (pagecapture.Shot, error) {
	return pagecapture.Photograph(ctx, p, p.view.CapturePage, scope, rootExpr)
}

// Load starts the load on the UI thread and waits for the page's events to
// settle it.
func (p panePage) Load(ctx context.Context, address string) error {
	b := &p.app.browser
	done := make(chan error, 1)
	update(p.app.win, func() {
		b.settleLoad(errors.New("another load replaced this one"))
		b.load = &agentLoad{done: done}
		b.startLoad(address)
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
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("timed out waiting for %s to load", address)
		}
		return fmt.Errorf("load %s: %w", address, ctx.Err())
	}
}
