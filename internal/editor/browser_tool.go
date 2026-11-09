package editor

// browser_tool.go implements the pen.dev `browser` tool over the browser
// pane: load a page, import it or one of its elements as layers, or read an
// element back. The user sees the pane while the agent drives it. The tool
// waits for the page, so it runs off the UI thread and takes the thread only
// for short steps (see toolHost.response).

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"penpoc/internal/pen"
)

//go:embed dom_read.js
var domReadJS string

const (
	browserToolName    = "browser"
	browserLoadTimeout = 30 * time.Second
	browserReadTimeout = 30 * time.Second
)

// browserActions are the pinned actions, in the order the contract lists them.
var browserActions = []string{"load-page", "import-to-canvas", "screenshot-to-canvas", "return-element", "return-screenshot", "cdp"}

var browserTargets = []string{"full-page", "selection", "query"}

// browserSurface is a design window's browser pane, as the browser tool uses it.
type browserSurface interface {
	// openBrowser shows the pane and returns its page. UI thread only.
	openBrowser() (browserPage, error)
}

// browserPage is the pane's page. Both methods wait for the page, so they
// are called off the UI thread.
type browserPage interface {
	pageScripts
	// Capture photographs the page, or the element rootExpr evaluates to.
	Capture(ctx context.Context, scope shotScope, rootExpr string) (pageShot, error)
	// Load navigates to a normalised address and returns when the page has
	// loaded, or fails with the reason it did not.
	Load(ctx context.Context, url string) error
}

// browserRequest is the browser tool's payload. FilePath is Penpoc's own:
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
	errNoSelection     = errors.New("browser: there is no picked element. Penpoc imports an element as soon as it is picked in the browser pane, so use target \"query\" with a querySelector instead.")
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
		u, err := normalizeBrowserURL(req.URL)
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

// pageError reports a failure of script in the page by its own message.
func pageError(err error) error {
	var js *mygo.EvalError
	if errors.As(err, &js) {
		return errors.New("browser: " + js.Message)
	}
	return fmt.Errorf("browser: %w", err)
}

// browserTool runs one browser call. It runs off the UI thread.
func (h *toolHost) browserTool(clientID string, payload json.RawMessage) (any, error) {
	req, err := parseBrowserRequest(payload)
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
	h.onMain(func() { target, err = h.openBrowserTarget(clientID, req) })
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
		return h.placeScreenshot(clientID, target, req)
	default:
		return h.importElement(clientID, target, req)
	}
}

// browserTarget is the browser a call drives, and the design it belongs to.
type browserTarget struct {
	session *session
	path    string
	turn    *agentTurn
	page    browserPage
}

// openBrowserTarget finds the design's window, opening the design when it is
// closed, and shows its browser. UI thread only.
func (h *toolHost) openBrowserTarget(clientID string, req browserRequest) (browserTarget, error) {
	if h.endedTurns[clientID] {
		return browserTarget{}, errors.New("this agent turn has ended")
	}
	turn := h.turns[clientID]
	if turn != nil && req.FilePath != "" && !turn.allows(req.FilePath) {
		return browserTarget{}, turn.scopeError(req.FilePath)
	}
	s, err := h.pickOrOpen(turn, req.FilePath)
	if err != nil {
		return browserTarget{}, err
	}
	if s.browser == nil {
		return browserTarget{}, errors.New("browser: this design has no editor window with a browser; the browser needs the Penpoc app")
	}
	page, err := s.browser.openBrowser()
	if err != nil {
		return browserTarget{}, fmt.Errorf("browser: could not open the browser: %w", err)
	}
	return browserTarget{session: s, path: h.pathOfSession(s), turn: turn, page: page}, nil
}

// pathOfSession is the path an open design's session is registered under.
func (h *toolHost) pathOfSession(s *session) string {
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

// readElement returns the target's DOM and computed styles as JSON text.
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

// screenshot returns the target as an image, leaving the design alone.
func (t browserTarget) screenshot(req browserRequest) (*imageResult, error) {
	shot, err := t.capture(req)
	if err != nil {
		return nil, err
	}
	return &imageResult{Type: "image", MimeType: "image/png", Data: shot.PNG, Info: map[string]any{"width": shot.Width, "height": shot.Height}}, nil
}

func (t browserTarget) capture(req browserRequest) (pageShot, error) {
	scope := shotPage
	if req.Target == "query" {
		scope = shotElement
	}
	shot, err := t.page.Capture(context.Background(), scope, req.rootExpr())
	if err != nil {
		return pageShot{}, pageError(err)
	}
	return shot, nil
}

// placeScreenshot captures the target off the UI thread, then adds it to the
// design as an image layer on the UI thread, as one undo step of the agent's
// turn.
func (h *toolHost) placeScreenshot(clientID string, t browserTarget, req browserRequest) (any, error) {
	shot, err := t.capture(req)
	if err != nil {
		return nil, err
	}
	var node *pen.Node
	h.onMain(func() {
		err = h.editBrowserDesign(clientID, t, func(x, y float64) error {
			var addErr error
			node, addErr = t.session.addScreenshot(shot, x, y)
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
func (h *toolHost) importElement(clientID string, t browserTarget, req browserRequest) (any, error) {
	capture, err := captureDOM(t.page, req.rootExpr(), req.Target == "full-page")
	if err != nil {
		return nil, pageError(err)
	}
	var imported domImport
	h.onMain(func() {
		err = h.editBrowserDesign(clientID, t, func(x, y float64) error {
			var importErr error
			imported, importErr = t.session.importDOMCapture(capture, x, y)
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
func (h *toolHost) editBrowserDesign(clientID string, t browserTarget, add func(x, y float64) error) error {
	if h.endedTurns[clientID] {
		return errors.New("this agent turn ended before the capture was added")
	}
	run := func() (any, error) {
		x, y := t.session.freeSpot()
		return nil, add(x, y)
	}
	if t.turn == nil {
		_, err := run()
		return err
	}
	_, err := h.editInTurn(t.turn, t.path, t.session, run)
	return err
}
