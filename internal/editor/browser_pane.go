package editor

// browser_pane.go is the standalone browser: a pane of the editor window
// holding a web view beside the canvas, with a URL bar, history buttons,
// device presets and zoom. It needs no browser node, so the user can open
// their running app (localhost included) and look at it next to the design.

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// browserPane is a window's browser. The web view is created on first open
// and kept, page and history included, while the pane is closed.
type browserPane struct {
	open   bool
	view   *mygo.WebView
	addr   string // text of the URL field
	device string // label of the chosen device preset
	zoom   string // label of the chosen zoom
	notice string // why the last load or navigation did not happen
	// pending is the address last typed, until a page or a failure answers;
	// failed is the address whose load failed, which the engine then shows
	// as its error page.
	pending, failed string
	// importing is set while a page capture runs; picking while the page
	// waits for the person to click an element. pickToken names the pick
	// and stopPick ends it.
	importing, picking bool
	pickToken          string
	// shotMode is the chosen kind of screenshot; pickForShot is set while
	// the pick in progress is for a screenshot rather than an import.
	shotMode    string
	pickForShot bool
	stopPick    context.CancelFunc
	// load is the load an agent waits for, settled by the page's events.
	load *agentLoad
}

// agentLoad is an agent's load-page waiting for its page. The page's events
// settle it, on the UI thread: a failure at any time, a finish once the
// navigation has committed (a finish before that belongs to the page it
// replaces, such as the blank page a new view starts on).
type agentLoad struct {
	done      chan error
	committed bool
}

// settleLoad ends the agent's load, if any, with its outcome.
func (b *browserPane) settleLoad(err error) {
	if b.load != nil {
		b.load.done <- err
		b.load = nil
	}
}

// toggleBrowser shows or hides the pane.
func (a *editorApp) toggleBrowser() {
	b := &a.browser
	if b.open {
		a.cancelPick()
		b.open = false
		return
	}
	if err := a.showBrowser(); err != nil {
		a.sess.status = "Could not open the browser: " + err.Error()
	}
}

// showBrowser opens the pane, creating its web view the first time.
func (a *editorApp) showBrowser() error {
	b := &a.browser
	if b.view == nil {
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
		return err
	}
	b.view = view
	b.device = browserDevices[0].Label()
	b.zoom = browserZoomLabel(1)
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
			b.addr, b.pending = url, ""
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

// loadBrowserAddress loads what the URL field holds.
func (a *editorApp) loadBrowserAddress() {
	b := &a.browser
	u, err := normalizeBrowserURL(b.addr)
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

func (a *editorApp) browserPane(c *ui.Context) {
	b := &a.browser
	p := appPalette(c)
	page := b.view.Page()
	ui.Column(c).Grow(1).MinWidth(360).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 1, 0, 1).Children(func() {
		ui.Row(c).FillWidth().Height(48).Padding(0, 12).Gap(4).AlignItems(ui.Center).Children(func() {
			components.IconButton(c, lucide.ArrowLeft(), "Back", components.IconButtonPlain).Disabled(!page.CanGoBack()).OnClick(page.GoBack)
			components.IconButton(c, lucide.ArrowRight(), "Forward", components.IconButtonPlain).Disabled(!page.CanGoForward()).OnClick(page.GoForward)
			components.IconButton(c, lucide.RotateCw(), "Reload", components.IconButtonPlain).OnClick(page.Reload)
			components.TextBox(c.Key("browser-url"), &b.addr, components.TextBoxOptions{LeadingIcon: lucide.Globe()}).
				Label("Web address").Placeholder("localhost:3000").Grow(1).MinWidth(0).OnSubmit(a.loadBrowserAddress)
			components.IconButton(c, lucide.X(), "Close browser", components.IconButtonPlain).OnClick(a.toggleBrowser)
		})
		ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			labels := make([]string, len(browserDevices))
			for i, d := range browserDevices {
				labels[i] = d.Label()
			}
			ui.Select(c.Key("browser-device"), &b.device, labels).Label("Device").Grow(1).MinWidth(0)
			levels := make([]string, len(browserZoomLevels))
			for i, z := range browserZoomLevels {
				levels[i] = browserZoomLabel(z)
			}
			if ui.Select(c.Key("browser-zoom"), &b.zoom, levels).Label("Zoom").Width(90).Changed() {
				page.SetZoomFactor(browserZoomByLabel(b.zoom))
			}
		})
		a.browserImportRow(c)
		if b.notice != "" {
			components.Text(c, b.notice).Wrap().TextColor(c.Theme().Danger).FontSize(12).Padding(0, 12, 8, 12)
		}
		a.browserViewport(c)
	})
}

// browserViewport shows the page: filling the pane, or at a device preset's
// size (scaled by the zoom) inside a scrolling area.
func (a *editorApp) browserViewport(c *ui.Context) {
	b := &a.browser
	p := appPalette(c)
	w, h, fit := browserDeviceByLabel(b.device).viewport(browserZoomByLabel(b.zoom))
	if fit {
		ui.WebView(c, b.view).Grow(1).Border(1, p.border).BorderWidth(1, 0, 0, 0)
		return
	}
	ui.ScrollBoth(c.Key("browser-viewport")).Grow(1).FillWidth().Background(p.canvas).Padding(16).Children(func() {
		// The 1px border is inside the element's size: add it so the page
		// gets exactly the preset's viewport.
		ui.WebView(c, b.view).Size(w+2, h+2).Border(1, p.border)
	})
}

// browserImportRow offers importing the page, or one element picked in it,
// as layers in the active design.
func (a *editorApp) browserImportRow(c *ui.Context) {
	b := &a.browser
	loaded := b.view.Page().URL() != "" && b.view.Page().URL() != "about:blank"
	p := appPalette(c)
	ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Button(c.Key("browser-import-page"), "Import page", components.ButtonSecondary).
			Disabled(!loaded || b.importing || b.picking).OnClick(a.importBrowserPage)
		pick := "Pick element"
		if b.picking {
			pick = "Cancel pick"
		}
		components.Button(c.Key("browser-pick"), pick, components.ButtonSecondary).
			Disabled(!loaded || b.importing).OnClick(a.togglePick)
		if b.picking {
			components.Text(c, "Click an element. Esc cancels.").TextColor(p.muted).FontSize(12)
		} else if b.importing {
			components.Text(c, "Working…").TextColor(p.muted).FontSize(12)
		}
	})
	ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Select(c.Key("browser-shot-mode"), &b.shotMode, shotModes).Label("Screenshot of").Grow(1).MinWidth(0)
		components.Button(c.Key("browser-shot"), "Screenshot", components.ButtonSecondary).
			Disabled(!loaded || b.importing || b.picking).OnClick(a.screenshotBrowser)
	})
}

// openBrowser shows the pane for the browser tool and returns its page.
func (a *editorApp) openBrowser() (browserPage, error) {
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

// Capture photographs the page; see capturePage.
func (p panePage) Capture(ctx context.Context, scope shotScope, rootExpr string) (pageShot, error) {
	return capturePage(ctx, p.Page, p.view.CapturePage, scope, rootExpr)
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
		if err := p.Page.LoadURL(address); err != nil {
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
