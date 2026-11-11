package tools

// browser_tool.go implements the pen.dev `browser` tool over the browser
// pane: load a page, import it or one of its elements as layers, or read an
// element back. The user sees the pane while the agent drives it. The tool
// waits for the page, so it runs off the UI thread and takes the thread only
// for short steps (see Host.response).

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

//go:embed dom_read.js
var domReadJS string

const (
	browserToolName    = "browser"
	browserLoadTimeout = 30 * time.Second
	browserReadTimeout = 30 * time.Second
)

var browserActions = []string{"load-page", "import-to-canvas", "screenshot-to-canvas", "return-element", "return-screenshot", "cdp"}

var browserTargets = []string{"full-page", "selection", "query"}

// BrowserPage is the pane's page. Both methods wait for the page, so they
// are called off the UI thread.
type BrowserPage interface {
	PageScripts
	Capture(ctx context.Context, scope ShotScope, rootExpr string) (PageShot, error)
	// Load navigates to a normalised address and returns when the page has
	// loaded, or fails with the reason it did not.
	Load(ctx context.Context, url string) error
}

// browserRequest is the browser tool's payload. FilePath is Maquette's own:
// it names the design whose window holds the browser.
type browserRequest struct {
	Action        string         `json:"action"`
	FilePath      string         `json:"filePath"`
	NodeID        string         `json:"nodeId"`
	Target        string         `json:"target"`
	QuerySelector string         `json:"querySelector"`
	URL           string         `json:"url"`
	Method        string         `json:"method"`
	Params        map[string]any `json:"params"`
}

var (
	errNoSelection     = errors.New("browser: there is no picked element. Maquette imports an element as soon as it is picked in the browser pane, so use target \"query\" with a querySelector instead.")
	errNodeUnsupported = errors.New("browser: driving a browser node is not supported yet. Omit nodeId to use the browser pane.")
)

// cdpUnsupported explains why cdp cannot run here: the DevTools protocol is
// Chromium's, and the framework offers no call for it.
func cdpUnsupported() error {
	switch runtime.GOOS {
	case "windows":
		return errors.New("browser: cdp is not available. The browser is WebView2, which is Chromium-based, but the app framework does not expose a DevTools protocol call. Use load-page, return-element or import-to-canvas.")
	case "darwin":
		return errors.New("browser: cdp is not supported on this platform. The browser is WKWebView, which is not Chromium-based. Use load-page, return-element or import-to-canvas.")
	default:
		return errors.New("browser: cdp is not supported on this platform. The browser is WebKitGTK, which is not Chromium-based. Use load-page, return-element or import-to-canvas.")
	}
}

// parseBrowserRequest checks the payload against the contract. URL is
// returned normalised, with the pane's address rules.
func parseBrowserRequest(payload json.RawMessage) (browserRequest, error) {
	var req browserRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return req, fmt.Errorf("browser: invalid payload: %w", err)
	}
	if !slices.Contains(browserActions, req.Action) {
		return req, fmt.Errorf("browser: action must be one of %s", strings.Join(browserActions, ", "))
	}
	if req.NodeID != "" {
		return req, errNodeUnsupported
	}
	if req.Target == "" {
		req.Target = "full-page"
	}
	if !slices.Contains(browserTargets, req.Target) {
		return req, fmt.Errorf("browser: target must be one of %s", strings.Join(browserTargets, ", "))
	}
	switch req.Action {
	case "load-page":
		u, err := NormalizeBrowserURL(req.URL)
		if err != nil {
			return req, fmt.Errorf("browser: url: %w", err)
		}
		req.URL = u
	case "cdp":
		if strings.TrimSpace(req.Method) == "" {
			return req, errors.New("browser: method required when action is cdp")
		}
	default:
		if req.Target == "query" && strings.TrimSpace(req.QuerySelector) == "" {
			return req, errors.New(`browser: querySelector required when target is "query"`)
		}
	}
	return req, nil
}

// rootExpr is the script expression for the element the request targets.
func (r browserRequest) rootExpr() string {
	if r.Target != "query" {
		return "document.documentElement"
	}
	sel, _ := json.Marshal(r.QuerySelector)
	return fmt.Sprintf(`(function (sel) {
  const el = document.querySelector(sel);
  if (!el) throw new Error('no element matches ' + sel);
  return el;
})(%s)`, sel)
}

func pageError(err error) error {
	var js *mygo.EvalError
	if errors.As(err, &js) {
		return errors.New("browser: " + js.Message)
	}
	return fmt.Errorf("browser: %w", err)
}

func (c *toolCall) browserTool() (any, error) {
	req, err := parseBrowserRequest(c.payload)
	if err != nil {
		return nil, err
	}
	switch req.Action {
	case "cdp":
		return nil, cdpUnsupported()
	}
	if req.Target == "selection" {
		return nil, errNoSelection
	}
	var target browserTarget
	c.env.OnMain(func() { target, err = c.openBrowserTarget(req) })
	if err != nil {
		return nil, err
	}
	switch req.Action {
	case "load-page":
		return target.load(req)
	case "return-element":
		return target.readElement(req)
	case "return-screenshot":
		return target.screenshot(req)
	case "screenshot-to-canvas":
		return c.placeScreenshot(target, req)
	default:
		return c.importElement(target, req)
	}
}

type browserTarget struct {
	session *session.Session
	path    string
	page    BrowserPage
}

// openBrowserTarget finds the design's window, opening the design when it is
// closed, and shows its browser. UI thread only.
func (c *toolCall) openBrowserTarget(req browserRequest) (browserTarget, error) {
	s, err := c.pickOrOpen(c.turn, req.FilePath)
	if err != nil {
		return browserTarget{}, err
	}
	page, err := c.env.OpenBrowser(s)
	if errors.Is(err, ErrNoBrowser) {
		return browserTarget{}, errors.New("browser: this design has no editor window with a browser; the browser needs the Maquette app")
	}
	if err != nil {
		return browserTarget{}, fmt.Errorf("browser: could not open the browser: %w", err)
	}
	return browserTarget{session: s, path: c.pathOfSession(s), page: page}, nil
}

func (h *Host) pathOfSession(s *session.Session) string {
	for path, open := range h.sessions {
		if open == s {
			return path
		}
	}
	return ""
}

func (t browserTarget) load(req browserRequest) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), browserLoadTimeout)
	defer cancel()
	if err := t.page.Load(ctx, req.URL); err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	raw, err := t.page.EvalContext(ctx, "({url: location.href, title: document.title})")
	if err != nil {
		return nil, pageError(err)
	}
	info, _ := raw.(map[string]any)
	return map[string]any{"ok": true, "filePath": t.path, "url": info["url"], "title": info["title"]}, nil
}

func (t browserTarget) readElement(req browserRequest) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), browserReadTimeout)
	defer cancel()
	raw, err := t.page.EvalContext(ctx, fmt.Sprintf("(%s)(%s)", domReadJS, req.rootExpr()))
	if err != nil {
		return nil, pageError(err)
	}
	text, ok := raw.(string)
	if !ok {
		return nil, errors.New("browser: the page returned nothing")
	}
	return text, nil
}

func (t browserTarget) screenshot(req browserRequest) (*ImageResult, error) {
	shot, err := t.capture(req)
	if err != nil {
		return nil, err
	}
	return &ImageResult{Type: "image", MimeType: "image/png", Data: shot.PNG, Info: map[string]any{"width": shot.Width, "height": shot.Height}}, nil
}

func (t browserTarget) capture(req browserRequest) (PageShot, error) {
	scope := ShotPage
	if req.Target == "query" {
		scope = ShotElement
	}
	shot, err := t.page.Capture(context.Background(), scope, req.rootExpr())
	if err != nil {
		return PageShot{}, pageError(err)
	}
	return shot, nil
}

// placeScreenshot captures the target off the UI thread, then adds it to the
// design as an image layer on the UI thread, as one undo step of the agent's
// turn.
func (c *toolCall) placeScreenshot(t browserTarget, req browserRequest) (any, error) {
	shot, err := t.capture(req)
	if err != nil {
		return nil, err
	}
	var node *mqt.Node
	c.env.OnMain(func() {
		err = c.editBrowserDesign(t, func(x, y float64) error {
			var addErr error
			node, addErr = t.session.AddScreenshot(shot.PNG, shot.Width, shot.Height, x, y)
			return addErr
		})
	})
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": t.path, "nodeId": node.ID, "name": node.Str("name"),
		"width": shot.Width, "height": shot.Height,
		"message": "Added the screenshot as an image layer.",
	}, nil
}

// importElement captures the target off the UI thread, then imports it as
// layers on the UI thread, as one undo step of the agent's turn.
func (c *toolCall) importElement(t browserTarget, req browserRequest) (any, error) {
	capture, err := CaptureDOM(t.page, req.rootExpr(), req.Target == "full-page")
	if err != nil {
		return nil, pageError(err)
	}
	var imported session.DOMImport
	c.env.OnMain(func() {
		err = c.editBrowserDesign(t, func(x, y float64) error {
			var importErr error
			imported, importErr = t.session.ImportDOMCapture(capture, x, y)
			return importErr
		})
	})
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": t.path, "nodeId": imported.RootID, "name": imported.Name,
		"layers": imported.Summary.Layers, "boundValues": imported.Summary.Bound, "missingImages": imported.Summary.MissingImages,
		"message": imported.Summary.String(),
	}, nil
}

// editBrowserDesign runs an edit that adds content beside the design's
// existing content, inside the agent's turn when there is one. UI thread only.
func (c *toolCall) editBrowserDesign(t browserTarget, add func(x, y float64) error) error {
	if c.endedTurns[c.clientID] {
		return errors.New("this agent turn ended before the capture was added")
	}
	_, err := c.edit(t.path, t.session, func() (any, error) {
		x, y := t.session.FreeSpot()
		return nil, add(x, y)
	})
	return err
}
