package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/pagecapture"
	"blueline/internal/projects"
	"blueline/internal/session"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	shot     pagecapture.Shot
	shotErr  error
	shots    []pagecapture.ShotScope
	shotRoot []string
}

func (p *stubPage) Capture(_ context.Context, scope pagecapture.ShotScope, rootExpr string) (pagecapture.Shot, error) {
	p.shots = append(p.shots, scope)
	p.shotRoot = append(p.shotRoot, rootExpr)
	return p.shot, p.shotErr
}

// The capture and read scripts are told apart by their parameters.
const captureScript, readScript = "findOnly", "MAX_TEXT"

func (p *stubPage) EvalContext(_ context.Context, code string) (any, error) {
	p.scripts = append(p.scripts, code)
	if p.noMatch && (strings.Contains(code, captureScript) || strings.Contains(code, readScript)) {
		return nil, &pagecapture.ScriptError{Message: "no element matches .missing"}
	}
	switch {
	case strings.Contains(code, captureScript):
		return map[string]any{"json": string(p.capture), "timing": map[string]any{"walk": 1.0}, "nodes": 1.0}, nil
	case strings.Contains(code, readScript):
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

func (s *stubSurface) openBrowser() (pagecapture.Page, error) {
	s.opens++
	return s.page, nil
}

func browserToolHost(t *testing.T) (*Host, *session.Session, *stubSurface) {
	t.Helper()
	s := plainSession(t)
	surface := &stubSurface{page: &stubPage{capture: readCapture(t), title: "Sample", finalURL: "http://localhost:3000/"}}
	path := filepath.Join(t.TempDir(), ".blueline", "a.ble")
	h := newTestHost(map[string]*session.Session{path: s})
	testEnv(h).browser = func(*session.Session) (pagecapture.Page, error) { return surface.openBrowser() }
	return h, s, surface
}

func callBrowser(h *Host, args map[string]any) (any, error) {
	payload, _ := json.Marshal(args)
	return h.callFrom("", browserToolName, payload)
}

func TestBrowserToolRejectsBadArguments(t *testing.T) {
	h, _, surface := browserToolHost(t)
	cases := map[string]struct {
		args map[string]any
		want string
	}{
		"no action":          {map[string]any{}, "action must be one of"},
		"unknown action":     {map[string]any{"action": "click"}, "action must be one of"},
		"unknown target":     {map[string]any{"action": "return-element", "target": "tab"}, "target must be one of"},
		"query needs a path": {map[string]any{"action": "import-to-canvas", "target": "query"}, "querySelector required"},
		"load needs a url":   {map[string]any{"action": "load-page"}, "url"},
		"file url":           {map[string]any{"action": "load-page", "url": "file:///etc/passwd"}, "not supported"},
		"plain http":         {map[string]any{"action": "load-page", "url": "http://example.com"}, "Plain http"},
		"cdp":                {map[string]any{"action": "cdp"}, "action must be one of"},
		"selection":          {map[string]any{"action": "return-element", "target": "selection"}, "target must be one of"},
		"negative repeats":   {map[string]any{"action": "import-to-canvas", "maxRepeats": -1}, "maxRepeats must be 0 or more"},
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
	root.Each(func(n *ble.Node) bool {
		if n.Type == "text" && textContext == "" {
			textContext = n.Str("context")
		}
		return true
	})
	if textContext == "" {
		t.Fatal("imported text has no source tag")
	}
	if !strings.Contains(surface.page.scripts[0], "document.documentElement") || !strings.HasSuffix(surface.page.scripts[0], ", true, 20, false, 8000000)") {
		t.Fatal("a full-page import did not capture the page")
	}

	if _, err := callBrowser(h, map[string]any{"action": "import-to-canvas", "target": "query", "querySelector": ".card"}); err != nil {
		t.Fatal(err)
	}
	last := surface.page.scripts[len(surface.page.scripts)-1]
	if !strings.Contains(last, `".card"`) || !strings.HasSuffix(last, ", false, 20, false, 8000000)") || len(s.Doc.Children) != 2 {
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

func TestBrowserToolImportReportsTrimmedRepeats(t *testing.T) {
	h, _, surface := browserToolHost(t)
	surface.page.capture = bytes.Replace(readCapture(t), []byte("{"), []byte(`{"trimmed":13980,`), 1)
	res, err := callBrowser(h, map[string]any{"action": "import-to-canvas", "maxRepeats": 5})
	if err != nil {
		t.Fatal(err)
	}
	if last := surface.page.scripts[len(surface.page.scripts)-1]; !strings.HasSuffix(last, ", true, 5, false, 8000000)") {
		t.Fatalf("maxRepeats 5 ran %.80s", last[len(last)-40:])
	}
	got := res.(map[string]any)
	if got["repeatedItemsLeftOut"] != 13980 || !strings.Contains(got["message"].(string), "left out 13980 items of long repeated lists") {
		t.Fatalf("import result %v", got)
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
	surface.page.shot = pagecapture.Shot{PNG: samplePNG(t, 40, 20), Width: 20, Height: 10}
	res, err := callBrowser(h, map[string]any{"action": "return-screenshot", "target": "query", "querySelector": ".card"})
	if err != nil {
		t.Fatal(err)
	}
	img, ok := res.(*ImageResult)
	if !ok || img.MimeType != "image/png" || !bytes.Equal(img.Data, surface.page.shot.PNG) || img.Info["width"] != 20.0 {
		t.Fatalf("return-screenshot returned %+v", res)
	}
	if surface.page.shots[0] != pagecapture.ShotElement || !strings.Contains(surface.page.shotRoot[0], `".card"`) {
		t.Fatalf("captured %v of %v", surface.page.shots, surface.page.shotRoot)
	}
	if _, err := callBrowser(h, map[string]any{"action": "return-screenshot"}); err != nil || surface.page.shots[1] != pagecapture.ShotPage {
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
	surface.page.shot = pagecapture.Shot{PNG: samplePNG(t, 40, 20), Width: 20, Height: 10, URL: "http://localhost:3000/login"}
	res, err := callBrowser(h, map[string]any{"action": "screenshot-to-canvas"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)
	if len(s.Doc.Children) != 1 || got["nodeId"] != s.Doc.Children[0].ID || s.WS.UndoDepth() != 1 {
		t.Fatalf("result %v; %d top-level nodes, undo depth %d", got, len(s.Doc.Children), s.WS.UndoDepth())
	}
	node := s.Doc.Children[0]
	fill, _ := node.Value("fill").([]any)
	file, _ := fill[0].(map[string]any)["url"].(string)
	if node.Type != "rectangle" || node.NumOr("width", 0) != 20 || node.NumOr("height", 0) != 10 {
		t.Fatalf("screenshot layer %+v", node)
	}
	if stored, err := os.ReadFile(filepath.Join(dir, file)); err != nil || !bytes.Equal(stored, surface.page.shot.PNG) {
		t.Fatalf("image beside the design: %v", err)
	}
	if got := s.Doc.Metadata()["url"]; got != "http://localhost:3000/login" {
		t.Fatalf("design metadata url = %q", got)
	}
	if !s.WS.Undo() || len(s.Doc.Children) != 0 || len(s.Doc.Metadata()) != 0 {
		t.Fatalf("one undo left %d nodes and metadata %v", len(s.Doc.Children), s.Doc.Metadata())
	}
}

func TestBrowserToolImportsWithinAnAgentTurn(t *testing.T) {
	h, s, _ := browserToolHost(t)
	path := h.pathOfSession(s)
	project := projects.Project{Name: "P", Path: filepath.Dir(filepath.Dir(path))}
	versions := recordVersions(h)
	token, err := h.beginTurnAs("", &project, "")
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

	outside, _ := json.Marshal(map[string]any{"action": "return-element", "filePath": "/elsewhere/.blueline/b.ble"})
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
// reach an MCP client: a rejected call is a tool error, a load a result.
func TestBrowserToolThroughTheToolHost(t *testing.T) {
	h, _, surface := browserToolHost(t)
	var dispatched int
	testEnv(h).dispatch = func(fn func()) { dispatched++; fn() }
	cs := connectMCP(t, h)

	load := callTool(t, cs, "browser", map[string]any{"action": "load-page", "url": "http://localhost:3000"})
	if load.IsError || !strings.Contains(resultText(t, load), `"title":"Sample"`) || len(surface.page.loaded) != 1 {
		t.Fatalf("load-page: %+v", load)
	}
	if dispatched == 0 {
		t.Fatal("the tool never took the UI thread")
	}
	for _, args := range []map[string]any{
		{"action": "return-element", "target": "query"},
	} {
		if res := callTool(t, cs, "browser", args); !res.IsError {
			t.Errorf("%v: not a tool error: %s", args, resultText(t, res))
		}
	}
}
