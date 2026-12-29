package editor

// browser.go implements the built-in browser workflows:
// browser nodes keep persisted url/zoom/scroll state in the document
// and can open a real webview window that writes its live state back;
// DOM capture (browser_import.go) turns a loaded page into editable layers.

import (
	"blueline/internal/ble"
	"blueline/internal/pagecapture"
	"fmt"

	"github.com/auron-labs/mygo"
)

// browserPageOptions keeps web content apart from native APIs: the page
// calls no Go method, and permissions, downloads and pop-up windows are
// refused.
var browserPageOptions = mygo.PageOptions{Untrusted: true}

// guardBrowserPage cancels navigations to addresses the browser does not
// open (file:, javascript:, plain http beyond loopback) and tells onBlock.
func guardBrowserPage(p *mygo.Page, onBlock func(url string)) {
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if _, err := pagecapture.NormalizeURL(e.URL); err == nil {
			return
		}
		e.PreventDefault()
		onBlock(e.URL)
	})
}

// openBrowserWindow opens the browser node's persisted URL in a real
// webview window sized to the node, restores its zoom and scroll, and
// writes live state back when the window navigates or closes.
func (cv *canvas) openBrowserWindow(e *ble.Expanded) {
	n := e.Node
	url := "about:blank"
	if saved := n.Str("url"); saved != "" {
		u, err := pagecapture.NormalizeURL(saved)
		if err != nil {
			cv.Status = err.Error()
			return
		}
		url = u
	}
	w, _ := n.Num("width")
	h, _ := n.Num("height")
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:          "Browse — " + url,
		URL:            url,
		Width:          int(w),
		Height:         int(h),
		UseContentSize: true,
		Page:           browserPageOptions,
	})
	p := win.Page()
	if p == nil {
		return
	}
	guardBrowserPage(p, func(blocked string) { cv.Status = "Blocked navigation to " + blocked })
	if cv.browserWins == nil {
		cv.browserWins = map[string]*mygo.Window{}
	}
	cv.browserWins[n.ID] = win
	win.OnClosed(func() { delete(cv.browserWins, n.ID) })
	// Page state is saved on the layer itself, not on its copy at a breakpoint.
	layer := e.Writable()
	if z, ok := n.Num("zoom"); ok && z > 0 {
		p.SetZoomFactor(z)
	}
	// Restore persisted scroll once the DOM is up.
	p.OnDOMReady(func() {
		sx, _ := n.Num("scrollX")
		sy, _ := n.Num("scrollY")
		_, _ = p.Eval(fmt.Sprintf("scrollTo(%g,%g)", sx, sy))
	})
	p.OnDidNavigate(func(newURL string) {
		cv.setNodeProp(layer, "url", newURL)
	})
	// Persist scroll+zoom while the page still exists.
	win.OnClose(func(_ *mygo.CloseEvent) {
		if st, err := mygo.EvalAs[map[string]any](p,
			"({x: scrollX, y: scrollY})"); err == nil {
			if x, ok := st["x"].(float64); ok {
				cv.setNodeProp(layer, "scrollX", x)
			}
			if y, ok := st["y"].(float64); ok {
				cv.setNodeProp(layer, "scrollY", y)
			}
		}
		cv.setNodeProp(layer, "zoom", p.ZoomFactor())
	})
}

func (cv *canvas) browserPage(e *ble.Expanded) *mygo.Page {
	if win := cv.browserWins[e.Node.ID]; win != nil && win.Page() != nil {
		return win.Page()
	}
	return nil
}

// setBrowserDevice applies a device preset's viewport size to a browser
// node; the live window adopts it on next open.
func (cv *canvas) setBrowserDevice(e *ble.Expanded, w, h float64) {
	cv.showError(cv.editProps("Set device", func() {
		cv.setProp(e, "width", w)
		cv.setProp(e, "height", h)
	}))
}

func (cv *canvas) setNodeProp(n *ble.Node, key string, v any) {
	cv.showError(cv.WS.EditSimple("Browser state", func(_ *ble.Document) { n.Set(key, v) }))
}

func (a *editorApp) newBrowserNode() {
	s := a.cv
	s.showError(s.WS.EditSimple("New browser node", func(d *ble.Document) {
		d.AddChild(s.DrawParent(), ble.NewNode(d.NewID("browser"), "browser", map[string]any{
			"name": "Browser", "x": 80.0, "y": 80.0, "width": 800.0, "height": 600.0,
			"url": "https://example.com/", "zoom": 1.0, "scrollX": 0.0, "scrollY": 0.0,
			"cornerRadius": 12.0, "stroke": newInk, "strokeWidth": 1.0,
		}))
	}))
}
