package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stubPage answers the scripts the browser tool runs, as a page would: the
// capture script gets the sample capture, the read script a description and
// a selector that matches nothing a script error.
type stubPage struct {
	capture  []byte
	read     string
	title    string
	noMatch  bool
	loadErr  error
	loaded   []string
	scripts  []string
	finalURL string
	shot     PageShot
	shotErr  error
	shots    []ShotScope
	shotRoot []string
}

func (p *stubPage) Capture(_ context.Context, scope ShotScope, rootExpr string) (PageShot, error) {
	p.shots = append(p.shots, scope)
	p.shotRoot = append(p.shotRoot, rootExpr)
	return p.shot, p.shotErr
}

func (p *stubPage) EvalContext(_ context.Context, code string) (any, error) {
	p.scripts = append(p.scripts, code)
	if p.noMatch && (strings.Contains(code, domCaptureJS) || strings.Contains(code, domReadJS)) {
		return nil, &mygo.EvalError{Message: "no element matches .missing"}
	}
	switch {
	case strings.Contains(code, domCaptureJS):
		return string(p.capture), nil
	case strings.Contains(code, domReadJS):
		return p.read, nil
	}
	return map[string]any{"url": p.finalURL, "title": p.title}, nil
}

func (p *stubPage) Load(_ context.Context, address string) error {
	p.loaded = append(p.loaded, address)
	return p.loadErr
}

type stubSurface struct {
	page  *stubPage
	opens int
}

func (s *stubSurface) openBrowser() (BrowserPage, error) {
	s.opens++
	return s.page, nil
}

func browserToolHost(t *testing.T) (*Host, *session.Session, *stubSurface) {
	t.Helper()
	s := plainSession(t)
	surface := &stubSurface{page: &stubPage{capture: readCapture(t), title: "Sample", finalURL: "http://localhost:3000/"}}
	path := filepath.Join(t.TempDir(), ".maquette", "a.mqt")
	h := newTestHost(map[string]*session.Session{path: s})
	testEnv(h).browser = func(*session.Session) (BrowserPage, error) { return surface.openBrowser() }
	return h, s, surface
}

func callBrowser(h *Host, args map[string]any) (any, error) {
	payload, _ := json.Marshal(args)
	return h.callFrom("", browserToolName, payload)
}

func assertBrowserToolActionsArePinned(t *testing.T, tool *mcp.Tool) {
	t.Helper()
	if tool == nil {
		t.Fatal("browser not advertised")
	}
	reference, err := os.ReadFile("../../reference/REFERENCE.md")
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := json.Marshal(tool.InputSchema)
	var parsed struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(schema, &parsed); err != nil {
		t.Fatal(err)
	}
	actions := parsed.Properties["action"].Enum
	if len(actions) != 6 || len(parsed.Required) != 1 || parsed.Required[0] != "action" {
		t.Fatalf("browser schema: actions %v, required %v", actions, parsed.Required)
	}
	for _, action := range actions {
		if !strings.Contains(string(reference), "`"+action+"`") {
			t.Errorf("action %q is not one the pinned reference lists", action)
		}
	}
	for _, name := range []string{"nodeId", "target", "querySelector", "url", "method", "params"} {
		if _, ok := parsed.Properties[name]; !ok {
			t.Errorf("browser schema lacks the contract's %q", name)
		}
	}
}

func TestBrowserToolRejectsBadArguments(t *testing.T) {
	h, _, surface := browserToolHost(t)
	cases := map[string]struct {
		args map[string]any
		want string
	}{
		"no action":          {map[string]any{}, "action must be one of"},
		"unknown action":     {map[string]any{"action": "click"}, "action must be one of"},
		"node":               {map[string]any{"action": "return-element", "nodeId": "b1"}, "browser node"},
		"unknown target":     {map[string]any{"action": "return-element", "target": "tab"}, "target must be one of"},
		"query needs a path": {map[string]any{"action": "import-to-canvas", "target": "query"}, "querySelector required"},
		"load needs a url":   {map[string]any{"action": "load-page"}, "url"},
		"file url":           {map[string]any{"action": "load-page", "url": "file:///etc/passwd"}, "not supported"},
		"plain http":         {map[string]any{"action": "load-page", "url": "http://example.com"}, "Plain http"},
		"cdp needs a method": {map[string]any{"action": "cdp"}, "method required"},
		"params not object":  {map[string]any{"action": "cdp", "method": "Page.enable", "params": "x"}, "invalid payload"},
	}
	for name, c := range cases {
		if _, err := callBrowser(h, c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one containing %q", name, err, c.want)
		}
	}
	if surface.opens != 0 {
		t.Fatal("a rejected call opened the browser")
	}
}

func TestBrowserToolReportsUnsupportedActions(t *testing.T) {
	h, s, surface := browserToolHost(t)
	_, err := callBrowser(h, map[string]any{"action": "cdp", "method": "Runtime.evaluate", "params": map[string]any{"expression": "1"}})
	if err == nil || !strings.Contains(err.Error(), "cdp") || !strings.Contains(err.Error(), "Chromium") {
		t.Errorf("cdp: error %v, want an unsupported-platform error", err)
	}
	if _, err := callBrowser(h, map[string]any{"action": "return-element", "target": "selection"}); err == nil || !strings.Contains(err.Error(), "no picked element") {
		t.Errorf("selection: error %v", err)
	}
	if surface.opens != 0 || s.Doc.NodeCount() != 0 {
		t.Fatal("an unavailable action touched the browser or the design")
	}
}

func TestBrowserToolLoadsAPage(t *testing.T) {
	h, _, surface := browserToolHost(t)
	res, err := callBrowser(h, map[string]any{"action": "load-page", "url": "localhost:3000"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)
	if got["url"] != "http://localhost:3000/" || got["title"] != "Sample" || got["ok"] != true {
		t.Fatalf("result %v", got)
	}
	if len(surface.page.loaded) != 1 || surface.page.loaded[0] != "http://localhost:3000" || surface.opens != 1 {
		t.Fatalf("loaded %v after %d opens; want the normalised address once", surface.page.loaded, surface.opens)
	}

	surface.page.loadErr = errors.New("Could not load http://localhost:3000. Connection refused")
	if _, err := callBrowser(h, map[string]any{"action": "load-page", "url": "http://localhost:3000"}); err == nil || !strings.Contains(err.Error(), "Connection refused") {
		t.Fatalf("a failed load returned %v", err)
	}
}

func TestBrowserToolReturnsAnElementWithoutImporting(t *testing.T) {
	h, s, surface := browserToolHost(t)
	surface.page.read = `{"element":{"tag":"div"}}`
	res, err := callBrowser(h, map[string]any{"action": "return-element", "target": "query", "querySelector": ".card[data-x='1']"})
	if err != nil || res != surface.page.read {
		t.Fatalf("return-element: %v, %v", res, err)
	}
	if script := surface.page.scripts[0]; !strings.Contains(script, `".card[data-x='1']"`) {
		t.Fatalf("the selector did not reach the page: %.200s", script)
	}
	if s.Doc.NodeCount() != 0 || s.WS.UndoDepth() != 0 {
		t.Fatal("return-element changed the design")
	}

	surface.page.noMatch = true
	if _, err := callBrowser(h, map[string]any{"action": "return-element", "target": "query", "querySelector": ".missing"}); err == nil || err.Error() != "browser: no element matches .missing" {
		t.Fatalf("a selector matching nothing returned %v", err)
	}
}

func TestBrowserToolImportsAPageAndAnElement(t *testing.T) {
	h, s, surface := browserToolHost(t)
	res, err := callBrowser(h, map[string]any{"action": "import-to-canvas"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)
	id, _ := got["nodeId"].(string)
	root := s.Doc.Children[0]
	if id == "" || root.ID != id || got["layers"].(int) < 10 || s.WS.UndoDepth() != 1 {
		t.Fatalf("import result %v; root %q, undo depth %d", got, root.ID, s.WS.UndoDepth())
	}
	if root.Str("context") != "html" {
		t.Fatalf("imported root context %q, want the source tag", root.Str("context"))
	}
	var textContext string
	root.Each(func(n *mqt.Node) bool {
		if n.Type == "text" && textContext == "" {
			textContext = n.Str("context")
		}
		return true
	})
	if textContext == "" {
		t.Fatal("imported text has no source tag")
	}
	if !strings.Contains(surface.page.scripts[0], "document.documentElement") || !strings.HasSuffix(surface.page.scripts[0], ", true)") {
		t.Fatal("a full-page import did not capture the page")
	}

	if _, err := callBrowser(h, map[string]any{"action": "import-to-canvas", "target": "query", "querySelector": ".card"}); err != nil {
		t.Fatal(err)
	}
	last := surface.page.scripts[len(surface.page.scripts)-1]
	if !strings.Contains(last, `".card"`) || !strings.HasSuffix(last, ", false)") || len(s.Doc.Children) != 2 {
		t.Fatalf("an element import captured %.120s into %d top-level nodes", last, len(s.Doc.Children))
	}

	surface.page.noMatch = true
	if _, err := callBrowser(h, map[string]any{"action": "import-to-canvas", "target": "query", "querySelector": ".missing"}); err == nil || !strings.Contains(err.Error(), "no element matches") {
		t.Fatalf("importing a missing element returned %v", err)
	}
	if len(s.Doc.Children) != 2 {
		t.Fatal("a failed import changed the design")
	}
}

func samplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBrowserToolReturnsAScreenshotWithoutChangingTheDesign(t *testing.T) {
	h, s, surface := browserToolHost(t)
	surface.page.shot = PageShot{PNG: samplePNG(t, 40, 20), Width: 20, Height: 10}
	res, err := callBrowser(h, map[string]any{"action": "return-screenshot", "target": "query", "querySelector": ".card"})
	if err != nil {
		t.Fatal(err)
	}
	img, ok := res.(*ImageResult)
	if !ok || img.MimeType != "image/png" || !bytes.Equal(img.Data, surface.page.shot.PNG) || img.Info["width"] != 20.0 {
		t.Fatalf("return-screenshot returned %+v", res)
	}
	if surface.page.shots[0] != ShotElement || !strings.Contains(surface.page.shotRoot[0], `".card"`) {
		t.Fatalf("captured %v of %v", surface.page.shots, surface.page.shotRoot)
	}
	if _, err := callBrowser(h, map[string]any{"action": "return-screenshot"}); err != nil || surface.page.shots[1] != ShotPage {
		t.Fatalf("a default target did not capture the page: %v, %v", surface.page.shots, err)
	}
	if s.Doc.NodeCount() != 0 || s.WS.UndoDepth() != 0 {
		t.Fatal("return-screenshot changed the design")
	}

	surface.page.shotErr = errors.New("capture failed: no snapshot")
	if _, err := callBrowser(h, map[string]any{"action": "return-screenshot"}); err == nil || !strings.Contains(err.Error(), "no snapshot") {
		t.Fatalf("a failed capture returned %v", err)
	}
}

func TestBrowserToolPlacesAScreenshotOnTheCanvas(t *testing.T) {
	h, s, surface := browserToolHost(t)
	dir := s.Doc.Dir()
	surface.page.shot = PageShot{PNG: samplePNG(t, 40, 20), Width: 20, Height: 10}
	res, err := callBrowser(h, map[string]any{"action": "screenshot-to-canvas"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)
	if len(s.Doc.Children) != 1 || got["nodeId"] != s.Doc.Children[0].ID || s.WS.UndoDepth() != 1 {
		t.Fatalf("result %v; %d top-level nodes, undo depth %d", got, len(s.Doc.Children), s.WS.UndoDepth())
	}
	node := s.Doc.Children[0]
	fill, _ := node.Props["fill"].([]any)
	file, _ := fill[0].(map[string]any)["url"].(string)
	if node.Type != "rectangle" || node.NumOr("width", 0) != 20 || node.NumOr("height", 0) != 10 {
		t.Fatalf("screenshot layer %+v", node)
	}
	if stored, err := os.ReadFile(filepath.Join(dir, file)); err != nil || !bytes.Equal(stored, surface.page.shot.PNG) {
		t.Fatalf("image beside the design: %v", err)
	}
	if !s.WS.Undo() || len(s.Doc.Children) != 0 {
		t.Fatalf("one undo left %d nodes", len(s.Doc.Children))
	}
}

func TestBrowserToolImportsWithinAnAgentTurn(t *testing.T) {
	h, s, _ := browserToolHost(t)
	path := h.pathOfSession(s)
	project := projects.Project{Name: "P", Path: filepath.Dir(filepath.Dir(path))}
	versions := recordVersions(h)
	token, err := h.beginTurn(&project, "")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"action": "import-to-canvas", "filePath": path})
	for range 2 {
		if _, err := h.callFrom(token, browserToolName, payload); err != nil {
			t.Fatal(err)
		}
	}
	if s.WS.UndoDepth() != 1 || len(s.Doc.Children) != 2 {
		t.Fatalf("two imports in a turn: undo depth %d, %d top-level nodes; want one step", s.WS.UndoDepth(), len(s.Doc.Children))
	}
	if got := versions[path]; len(got) != 1 || got[0].reason != history.BeforeAgent {
		t.Fatalf("versions %+v; want one BeforeAgent version", got)
	}

	outside, _ := json.Marshal(map[string]any{"action": "return-element", "filePath": "/elsewhere/.maquette/b.mqt"})
	if _, err := h.callFrom(token, browserToolName, outside); err == nil || !strings.Contains(err.Error(), "project P") {
		t.Fatalf("a path outside the turn's project returned %v", err)
	}
	h.EndTurn(token)
	if _, err := h.callFrom(token, browserToolName, payload); err == nil || !strings.Contains(err.Error(), "turn has ended") {
		t.Fatalf("an ended turn returned %v", err)
	}
}

func TestBrowserToolWithoutAWindow(t *testing.T) {
	h, _, _ := browserToolHost(t)
	testEnv(h).browser = nil
	if _, err := callBrowser(h, map[string]any{"action": "return-element"}); err == nil || !strings.Contains(err.Error(), "no editor window") {
		t.Fatalf("a design without a window returned %v", err)
	}
}

// The tool runs off the UI thread when the host has one, and its results
// reach an MCP client: the unsupported cdp call is a tool error, a load a result.
func TestBrowserToolThroughTheToolHost(t *testing.T) {
	h, _, surface := browserToolHost(t)
	var dispatched int
	testEnv(h).dispatch = func(fn func()) { dispatched++; fn() }
	sock := shortSockPath(t)
	ln, err := ServeSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cs := connectMCP(t, sock)

	load := callTool(t, cs, "browser", map[string]any{"action": "load-page", "url": "http://localhost:3000"})
	if load.IsError || !strings.Contains(resultText(t, load), `"title":"Sample"`) || len(surface.page.loaded) != 1 {
		t.Fatalf("load-page: %+v", load)
	}
	if dispatched == 0 {
		t.Fatal("the tool never took the UI thread")
	}
	for _, args := range []map[string]any{
		{"action": "cdp", "method": "Page.captureScreenshot"},
	} {
		if res := callTool(t, cs, "browser", args); !res.IsError {
			t.Errorf("%v: not a tool error: %s", args, resultText(t, res))
		}
	}
}
