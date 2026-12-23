package toolhost

// browser_tool.go implements the `browser` tool over the browser
// pane: load a page, import it or one of its elements as layers, or read an
// element back. The user sees the pane while the agent drives it. The tool
// waits for the page, so it runs off the UI thread and takes the thread only
// for short steps (see Host.response).

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/session"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed dom_read.js
var domReadJS string

const (
	browserToolName    = "browser"
	browserLoadTimeout = 30 * time.Second
	browserReadTimeout = 30 * time.Second
)

var browserActions = []string{"load-page", "import-to-canvas", "screenshot-to-canvas", "return-element", "return-screenshot"}

var browserTargets = []string{"full-page", "query"}

// BrowserPage is the pane's page. Both methods wait for the page, so they
// are called off the UI thread.
type BrowserPage interface {
	PageScripts
	Capture(ctx context.Context, scope ShotScope, rootExpr string) (PageShot, error)
	// Load navigates to a normalised address and returns when the page has
	// loaded, or fails with the reason it did not.
	Load(ctx context.Context, url string) error
}

// browserRequest is the browser tool's payload. FilePath is Blueline's own:
// it names the design whose window holds the browser.
type browserRequest struct {
	Action        string `json:"action"`
	FilePath      string `json:"filePath"`
	Target        string `json:"target"`
	QuerySelector string `json:"querySelector"`
	URL           string `json:"url"`
	// MaxRepeats is how many items of each long repeated list an import
	// keeps: nil for DefaultKeepRepeats, 0 for all of them.
	MaxRepeats *int `json:"maxRepeats"`
}

// keepRepeats is how many items of each long repeated list to import, 0 for
// all of them.
func (r browserRequest) keepRepeats() int {
	if r.MaxRepeats == nil {
		return DefaultKeepRepeats
	}
	return *r.MaxRepeats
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
	if req.Target == "" {
		req.Target = "full-page"
	}
	if !slices.Contains(browserTargets, req.Target) {
		return req, fmt.Errorf("browser: target must be one of %s", strings.Join(browserTargets, ", "))
	}
	if req.MaxRepeats != nil && *req.MaxRepeats < 0 {
		return req, errors.New("browser: maxRepeats must be 0 or more")
	}
	switch req.Action {
	case "load-page":
		u, err := NormalizeBrowserURL(req.URL)
		if err != nil {
			return req, fmt.Errorf("browser: url: %w", err)
		}
		req.URL = u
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

// PageScriptError is a script that threw in the browser page. A BrowserPage
// returns it from EvalContext so the browser tool can report the page's message.
type PageScriptError struct{ Message string }

func (e *PageScriptError) Error() string { return "page script: " + e.Message }

func pageError(err error) error {
	if js, ok := errors.AsType[*PageScriptError](err); ok {
		return errors.New("browser: " + js.Message)
	}
	return fmt.Errorf("browser: %w", err)
}

func (c *toolCall) browserTool() (any, error) {
	req, err := parseBrowserRequest(c.payload)
	if err != nil {
		return nil, err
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
		return browserTarget{}, errors.New("browser: this design has no editor window with a browser; the browser needs the Blueline app")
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
	var node *ble.Node
	c.env.OnMain(func() {
		err = c.editBrowserDesign(t, func(x, y float64) error {
			var addErr error
			node, addErr = t.session.AddScreenshot(shot.PNG, shot.Width, shot.Height, x, y, shot.URL)
			return addErr
		})
	})
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": t.path, "nodeId": node.ID, "name": node.Str("name"),
		"width": shot.Width, "height": shot.Height,
		"message": "Added the screenshot as an image layer and recorded the page address as the design's \"url\" metadata.",
	}, nil
}

// importElement captures the target off the UI thread, then imports it as
// layers on the UI thread, as one undo step of the agent's turn.
func (c *toolCall) importElement(t browserTarget, req browserRequest) (any, error) {
	capture, err := CaptureDOM(t.page, req.rootExpr(), req.Target == "full-page", req.keepRepeats())
	if err != nil {
		return nil, pageError(err)
	}
	var imported session.DOMImport
	c.env.OnMain(func() {
		start := time.Now()
		err = c.editBrowserDesign(t, func(x, y float64) error {
			var importErr error
			imported, importErr = t.session.ImportDOMCapture(capture, x, y)
			return importErr
		})
		LogPerf("import %dms on the UI thread, %d layers", time.Since(start).Milliseconds(), imported.Summary.Layers)
	})
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": t.path, "nodeId": imported.RootID, "name": imported.Name,
		"layers": imported.Summary.Layers, "boundValues": imported.Summary.Bound, "missingImages": imported.Summary.MissingImages,
		"repeatedItemsLeftOut": imported.Summary.Trimmed,
		"message":              imported.Summary.String(),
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

const importPageToolName = "import_page"

// importPage imports a page the browser extension captured in the user's own
// browser, as layers at the design's free spot, and records the page address
// as the design's "url" metadata, as one undo step. It is not offered to
// agents. Fetching the page's remaining images blocks, so it runs off the UI
// thread and takes the thread only to edit.
func (c *toolCall) importPage() (any, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		URL      string `json:"url"`
		Capture  string `json:"capture"`
	}](c, invalidPayload(importPageToolName))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" || p.Capture == "" {
		return nil, errors.New("import_page: filePath and capture required")
	}
	capture, err := domimport.Prepare([]byte(p.Capture))
	if err != nil {
		return nil, fmt.Errorf("import_page: %w", err)
	}
	var imported session.DOMImport
	var path string
	c.env.OnMain(func() {
		var s *session.Session
		if s, err = c.pickOrOpen(c.turn, p.FilePath); err != nil {
			return
		}
		path = c.pathOfSession(s)
		_, err = c.edit(path, s, func() (any, error) {
			// One undo step for the layers and the address; the key is unique
			// so a second import is a step of its own.
			key := "import-page:" + strconv.FormatInt(time.Now().UnixNano(), 10)
			s.WS.Coalesce(key)
			defer s.WS.Coalesce("")
			x, y := s.FreeSpot()
			var importErr error
			if imported, importErr = s.ImportDOMCapture(capture, x, y); importErr != nil || p.URL == "" || p.URL == "about:blank" {
				return nil, importErr
			}
			s.WS.Coalesce(key)
			return nil, s.WS.Edit("Import page", func(d *ble.Document) error {
				d.SetMetadata("url", p.URL)
				return nil
			})
		})
	})
	if err != nil {
		return nil, fmt.Errorf("import_page: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": path, "nodeId": imported.RootID, "name": imported.Name,
		"layers": imported.Summary.Layers, "boundValues": imported.Summary.Bound, "missingImages": imported.Summary.MissingImages,
		"repeatedItemsLeftOut": imported.Summary.Trimmed,
		"message":              imported.Summary.String(),
	}, nil
}
