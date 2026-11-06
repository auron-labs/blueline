package editor

// browser.go implements the built-in browser workflows (IO-03/07/08):
// browser nodes keep persisted url/zoom/scroll state in the document
// and can open a real webview window that writes its live state back;
// DOM capture (dom_import.go) turns a loaded page into editable layers.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"

	"penpoc/internal/pen"
)

// ---------- live browser window (IO-07) ----------

// browserPageOptions keeps web content apart from native APIs: the page
// calls no Go method, and permissions, downloads and pop-up windows are
// refused.
var browserPageOptions = mygo.PageOptions{Untrusted: true}

// guardBrowserPage cancels navigations to addresses the browser does not
// open (file:, javascript:, plain http beyond loopback) and tells onBlock.
func guardBrowserPage(p *mygo.Page, onBlock func(url string)) {
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if browserURLAllowed(e.URL) {
			return
		}
		e.PreventDefault()
		onBlock(e.URL)
	})
}

// OpenBrowserWindow opens the browser node's persisted URL in a real
// webview window sized to the node, restores its zoom and scroll, and
// writes live state back when the window navigates or closes.
func (s *session) OpenBrowserWindow(e *pen.Expanded) {
	n := e.Node
	url := "about:blank"
	if saved := n.Str("url"); saved != "" {
		u, err := normalizeBrowserURL(saved)
		if err != nil {
			s.status = err.Error()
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
	guardBrowserPage(p, func(blocked string) { s.status = "Blocked navigation to " + blocked })
	if s.browserWins == nil {
		s.browserWins = map[string]*mygo.Window{}
	}
	s.browserWins[n.ID] = win
	win.OnClosed(func() { delete(s.browserWins, n.ID) })
	if z, ok := n.Num("zoom"); ok && z > 0 {
		p.SetZoomFactor(z)
	}
	// Restore persisted scroll once the DOM is up.
	p.OnDOMReady(func() {
		sx, _ := n.Num("scrollX")
		sy, _ := n.Num("scrollY")
		p.Eval(fmt.Sprintf("scrollTo(%g,%g)", sx, sy))
	})
	p.OnDidNavigate(func(newURL string) {
		s.setNodeProp(n, "url", newURL)
	})
	// Persist scroll+zoom while the page still exists.
	win.OnClose(func(e *mygo.CloseEvent) {
		if st, err := mygo.EvalAs[map[string]any](p,
			"({x: scrollX, y: scrollY})"); err == nil {
			if x, ok := st["x"].(float64); ok {
				s.setNodeProp(n, "scrollX", x)
			}
			if y, ok := st["y"].(float64); ok {
				s.setNodeProp(n, "scrollY", y)
			}
		}
		s.setNodeProp(n, "zoom", p.ZoomFactor())
	})
}

// BrowserPage returns the live window's page for a browser node, if open.
func (s *session) BrowserPage(e *pen.Expanded) *mygo.Page {
	if win := s.browserWins[e.Node.ID]; win != nil && win.Page() != nil {
		return win.Page()
	}
	return nil
}

// SetBrowserDevice applies a device preset's viewport size to a browser
// node; the live window adopts it on next open (IO-03 device controls).
func (s *session) SetBrowserDevice(e *pen.Expanded, w, h float64) {
	n := e.Node
	s.ws.EditSimple("Set device", func(d *pen.Document) {
		n.Set("width", w)
		n.Set("height", h)
	})
	s.refresh()
}

func (s *session) setNodeProp(n *pen.Node, key string, v any) {
	s.ws.EditSimple("Browser state", func(d *pen.Document) { n.Set(key, v) })
	s.refresh()
}

// cssColor converts "rgb(r,g,b)"/"rgba(r,g,b,a)"/"#hex" to the
// document's #RRGGBB(AA) convention, "" for transparent.
func cssColor(c string) string {
	c = strings.TrimSpace(c)
	if c == "" || c == "transparent" {
		return ""
	}
	if strings.HasPrefix(c, "#") {
		return strings.ToUpper(c)
	}
	var r, g, b, a int
	a = 255
	if strings.HasPrefix(c, "rgba(") {
		var af float64
		if _, err := fmt.Sscanf(c, "rgba(%d,%d,%d,%g)", &r, &g, &b, &af); err == nil {
			a = int(af * 255)
		}
	} else if _, err := fmt.Sscanf(c, "rgb(%d,%d,%d)", &r, &g, &b); err != nil {
		return ""
	}
	if a == 0 {
		return ""
	}
	if a < 255 {
		return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, a)
	}
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}
