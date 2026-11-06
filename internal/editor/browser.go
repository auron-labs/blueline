package editor

// browser.go implements the built-in browser workflows (IO-03/07/08):
// browser nodes keep persisted url/zoom/scroll state in the document
// and can open a real webview window that writes its live state back;
// a DOM-capture script turns a loaded page (or a Chrome-extension
// payload) into editable layers.

import (
	"encoding/json"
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

// ---------- DOM capture import (IO-03/08) ----------

// domCaptureJS walks the loaded page and emits a flat list of visible
// elements as JSON — the same payload shape a capture extension sends.
// It reads only layout/style/text, never executes page-privileged APIs.
const domCaptureJS = `(() => {
const out = [], W = document.documentElement.scrollWidth, H = document.documentElement.scrollHeight;
const walk = (el, depth) => {
  if (out.length > 800 || depth > 12) return;
  const r = el.getBoundingClientRect();
  if (r.width < 2 || r.height < 2) return;
  const cs = getComputedStyle(el);
  if (cs.display === 'none' || cs.visibility === 'hidden' || cs.opacity === '0') return;
  const text = el.childElementCount === 0 ? (el.innerText || '').trim() : '';
  out.push({tag: el.tagName.toLowerCase(),
    x: r.x + scrollX, y: r.y + scrollY, w: r.width, h: r.height,
    bg: cs.backgroundColor, color: cs.color, fs: parseFloat(cs.fontSize),
    fw: cs.fontWeight, radius: parseFloat(cs.borderTopLeftRadius) || 0,
    text: text.slice(0, 200)});
  for (const k of el.children) walk(k, depth + 1);
};
for (const k of document.body.children) walk(k, 0);
return JSON.stringify({w: W, h: H, nodes: out});
})()`

// ImportPage captures the live window's DOM into editable layers and
// inserts them next to the source browser node (IO-03).
func (s *session) ImportPage(p *mygo.Page, origin *pen.Expanded) error {
	raw, err := mygo.EvalAs[string](p, domCaptureJS)
	if err != nil {
		return fmt.Errorf("page capture: %w", err)
	}
	x, y := 0.0, 0.0
	if origin != nil {
		if b, ok := s.boxes[origin]; ok {
			x, y = b.X+b.W+40, b.Y
		}
	}
	return s.ImportDOMCapture([]byte(raw), p.URL(), x, y)
}

type domElement struct {
	Tag    string  `json:"tag"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	BG     string  `json:"bg"`
	Color  string  `json:"color"`
	FS     float64 `json:"fs"`
	FW     string  `json:"fw"`
	Radius float64 `json:"radius"`
	Text   string  `json:"text"`
}

// ImportDOMCapture converts a captured DOM payload — from the built-in
// browser or a browser-extension capture (IO-08) — into a group of
// editable nodes. The payload is pure data: no page script ever runs
// in the native process, keeping web content isolated.
func (s *session) ImportDOMCapture(data []byte, name string, ox, oy float64) error {
	var cap struct {
		W, H  float64
		Nodes []domElement
	}
	if err := json.Unmarshal(data, &cap); err != nil {
		return fmt.Errorf("dom capture: %w", err)
	}
	if len(cap.Nodes) == 0 {
		return fmt.Errorf("dom capture: no visible elements")
	}
	root := &pen.Node{Type: "group", ID: s.doc.NewID("page"), Props: map[string]any{
		"name": name, "x": ox, "y": oy, "width": cap.W, "height": cap.H,
	}}
	for _, el := range cap.Nodes {
		n := &pen.Node{ID: s.doc.NewID(el.Tag), Props: map[string]any{
			"name": el.Tag, "x": el.X, "y": el.Y, "width": el.W, "height": el.H,
		}}
		if el.Radius > 0 {
			n.Set("cornerRadius", el.Radius)
		}
		if el.Text != "" {
			n.Type = "text"
			n.Set("content", el.Text)
			if el.FS > 0 {
				n.Set("fontSize", el.FS)
			}
			if c := cssColor(el.Color); c != "" {
				n.Set("fill", []any{map[string]any{"type": "solid", "color": c}})
			}
		} else {
			n.Type = "rectangle"
			if c := cssColor(el.BG); c != "" {
				n.Set("fill", []any{map[string]any{"type": "solid", "color": c}})
			} else {
				n.Set("fill", []any{map[string]any{"type": "solid", "color": "#FFFFFF00"}})
			}
		}
		root.Children = append(root.Children, n)
	}
	err := s.ws.Edit("Import page", func(d *pen.Document) error {
		d.AddChild(s.drawParent(), root)
		return nil
	})
	if err != nil {
		return err
	}
	s.refresh()
	return nil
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
