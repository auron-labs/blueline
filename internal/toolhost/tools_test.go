package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/toolspec"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestToolTableAndDefinitionsAgree(t *testing.T) {
	definitions := map[string]bool{}
	for _, spec := range toolspec.Tools() {
		definitions[spec.Name] = true
	}
	seen := map[string]bool{}
	for _, tl := range tools {
		if seen[tl.name] {
			t.Errorf("tool %s is listed twice", tl.name)
		}
		seen[tl.name] = true
		if tl.internal {
			if definitions[tl.name] {
				t.Errorf("internal tool %s is defined in mcp_tools.json", tl.name)
			}
			continue
		}
		if !definitions[tl.name] {
			t.Errorf("tool %s has no definition in mcp_tools.json", tl.name)
		}
	}
	for name := range definitions {
		if !seen[name] {
			t.Errorf("mcp_tools.json defines %s, which is not a tool", name)
		}
	}
}

func TestExecuteStopsARunawaySnippetAndKeepsTheDocument(t *testing.T) {
	defer func(limit time.Duration) { snippetTimeLimit = limit }(snippetTimeLimit)
	snippetTimeLimit = 50 * time.Millisecond
	s := plainSession(t)
	before, _ := s.Doc.Bytes()
	if _, _, err := runSnippet(s, "doc.create('rectangle', {width: 20}); while (true) {}", "loop"); err == nil {
		t.Fatal("a snippet that never returns did not fail")
	}
	if after, _ := s.Doc.Bytes(); !bytes.Equal(before, after) {
		t.Fatal("the stopped snippet's edits were kept")
	}
}

func TestExecuteFindReturnsThePlainNode(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, "const id = doc.create('rectangle', {width: 20, name: 'Box'}); const n = doc.find(id); n.width = 99; return {n: n, again: doc.find(id), missing: doc.find('nope')}", "find")
	if err != nil {
		t.Fatal(err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	node := result["n"].(map[string]any)
	if node["type"] != "rectangle" || node["name"] != "Box" || node["id"] == nil {
		t.Fatalf("find returned %v", node)
	}
	if again := result["again"].(map[string]any); again["width"] != float64(20) {
		t.Fatalf("editing the returned object changed the document: %v", again)
	}
	if result["missing"] != nil {
		t.Fatalf("find of an unknown id returned %v", result["missing"])
	}
}

func plainSession(t *testing.T) *session.Session {
	t.Helper()
	d := ble.NewDocument()
	d.SetDir(t.TempDir())
	return session.New(d)
}

func readCapture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "session", "testdata", "dom_capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestToolHost covers get_app_state, execute over the
// tool-request protocol, get_style, read_skill.
func TestToolHost(t *testing.T) {
	d := ble.NewDocument()
	d.SetDir(t.TempDir())
	s := session.New(d)
	h := newTestHost(map[string]*session.Session{"/tmp/a.ble": s})

	st, err := h.Call("get_app_state", nil)
	if err != nil || st.(map[string]any)["app"] != "blueline" {
		t.Fatalf("app state: %v %v", st, err)
	}
	res, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.ble","input":"doc.create('rectangle',{x:1,y:2,width:5,height:6,fill:'#FF0000'})"}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() != 1 {
		t.Fatalf("execute added %d nodes", d.NodeCount())
	}
	r := res.(map[string]any)
	if r["ok"] != true {
		t.Fatalf("execute result: %v", r)
	}
	// Bad input reports an error and leaves the doc alone.
	before := d.NodeCount()
	if _, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.ble","input":"syntax((("}`)); err == nil {
		t.Fatal("expected execute error")
	}
	if d.NodeCount() != before {
		t.Fatal("failed execute mutated document")
	}
	if _, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/missing.ble","input":"1"}`)); err == nil {
		t.Fatal("expected doc-not-open error")
	}
	st2, err := h.Call("get_style", json.RawMessage(`{"name":"starter"}`))
	if err != nil || st2.(map[string]any)["name"] != "starter" {
		t.Fatalf("get_style: %v %v", st2, err)
	}
	if txt := ReadSkill(""); !strings.Contains(txt, "execute") {
		t.Fatal("SKILL.md missing")
	}
}

func TestExecuteFrameDefaultsToNoLayout(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, "const f = doc.create('frame', {width: 200, height: 100}); const g = doc.create('frame', {width: 50, height: 50, layout: 'vertical'}); const a = doc.create('rectangle', {x: 10, y: 20, width: 5, height: 5}, f); return {f: doc.get(f, 'layout'), g: doc.get(g, 'layout'), a: doc.bounds(a)}", "frame")
	if err != nil {
		t.Fatal(err)
	}
	r := out.(map[string]any)["result"].(map[string]any)
	if r["f"] != "none" || r["g"] != "vertical" {
		t.Fatalf("layouts = %v, %v", r["f"], r["g"])
	}
	if b := r["a"].(map[string]any); b["x"] != float64(10) || b["y"] != float64(20) {
		t.Fatalf("child moved by an implicit layout: %v", b)
	}
}

func TestExecuteTextWithoutSizeHasNaturalBounds(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, "const a = doc.create('text', {content: 'Hello', fontSize: 20}); const b = doc.create('text', {content: 'Hello', fontSize: 20, textGrowth: 'auto'}); return [doc.bounds(a), doc.bounds(b)]", "text")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range out.(map[string]any)["result"].([]any) {
		box := b.(map[string]any)
		if box["width"].(float64) <= 0 || box["height"].(float64) <= 0 {
			t.Fatalf("auto-size text has bounds %v", box)
		}
	}
}

func TestExecuteRejectsInvalidInput(t *testing.T) {
	for _, snippet := range []string{
		"doc.create('text', {content: 'x', textGrowth: 'wrap'})",
		"const id = doc.create('text', {content: 'x'}); doc.set(id, 'textGrowth', 'fixed')",
		"doc.create('frame')",
		"doc.create('frame', 'oops')",
		"doc.create('frame', {}, 'missing')",
		"doc.createTree(null, {type: 'frame', children: [{type: 'text', textGrowth: 'bogus'}]})",
		"doc.createTree(null, {width: 5})",
	} {
		s := plainSession(t)
		if _, _, err := runSnippet(s, snippet, "bad"); err == nil {
			t.Errorf("%s did not fail", snippet)
		}
	}
}

func TestExecuteCreateTree(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, `const root = doc.createTree(null, {type: 'frame', x: 100, y: 50, width: 300, height: 200, children: [
		{type: 'rectangle', x: 10, y: 20, width: 40, height: 30},
		{type: 'frame', x: 60, y: 70, width: 100, height: 80, children: [{type: 'text', content: 'Hi'}]}]});
		return {root, tree: doc.tree(root, 3), inner: doc.bounds(doc.tree(root, 3).children[0].id)}`, "tree")
	if err != nil {
		t.Fatal(err)
	}
	r := out.(map[string]any)["result"].(map[string]any)
	tree := r["tree"].(map[string]any)
	kids := tree["children"].([]map[string]any)
	if len(kids) != 2 || len(kids[1]["children"].([]map[string]any)) != 1 {
		t.Fatalf("tree = %v", tree)
	}
	if b := r["inner"].(map[string]any); b["x"] != float64(110) || b["y"] != float64(70) {
		t.Fatalf("child bounds %v are not parent-relative", b)
	}
	if len(s.WS.Doc.Children) != 1 {
		t.Fatal("createTree added more than one top-level node")
	}
}

func TestExecuteCreateUsesChosenIDs(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, `const empty = doc.children().length;
		const button = doc.createTree(null, {type: "frame", id: "button", reusable: true, children: [{type: "text", id: "button-label", content: "Go"}]});
		const inst = doc.create("ref", {ref: "button", id: "cta"});
		return {empty, button, inst, paths: doc.descendants(inst).map(d => d.path)}`, "ids")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out.(map[string]any)["result"])
	if string(got) != `{"button":"button","empty":0,"inst":"cta","paths":["button-label"]}` {
		t.Fatalf("result %s", got)
	}
	for snippet, want := range map[string]string{
		`doc.create("rectangle", {id: "button"})`:          `id "button" is already used`,
		`doc.createTree(null, {type: "frame", id: "a/b"})`: `without "/"`,
		`doc.create("rectangle", {id: "kit:button"})`:      `without "/" or ":"`,
		`doc.set("button", "id", "renamed")`:               `cannot change "id"`,
		`doc.set("button", "children", [])`:                `cannot change "children"`,
		`doc.set("button-label", "textStyle", "body")`:     "applyTextStyle",
	} {
		if _, _, err := runSnippet(s, snippet, "bad id"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want mention of %q", snippet, err, want)
		}
	}
}

func TestExecuteGivesSlotContentIDs(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, `doc.createTree(null, {type: "frame", id: "card", reusable: true, children: [{type: "frame", id: "body", slot: []}]});
		const inst = doc.createTree(null, {type: "ref", ref: "card", descendants: {"body": {children: [
			{type: "frame", children: [{type: "text", content: "A"}]}, {type: "text", id: "b", content: "B"}]}}});
		const paths = doc.descendants(inst).map(d => d.path);
		doc.setOverride(inst, paths[2], {content: "A2"});
		return paths`, "slot ids")
	if err != nil {
		t.Fatal(err)
	}
	paths := out.(map[string]any)["result"].([]any)
	if len(paths) != 4 || paths[3] != "b" || slices.Contains(paths, any("")) {
		t.Fatalf("slot content paths %v", paths)
	}
}

func TestExecuteErrorNamesTheSnippetLine(t *testing.T) {
	_, _, err := runSnippet(plainSession(t), "const a = 1;\ndoc.move('ghost', 0, 0)", "bad")
	if err == nil || err.Error() != `no node "ghost" (line 2, column 5)` {
		t.Fatalf("error %v", err)
	}
}

func TestExecuteAcceptsTypeScript(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, "interface Box { w: number }\nconst b: Box = { w: 20 };\nconst id: string = doc.create('rectangle', { width: b.w });\nreturn doc.get(id, 'width') as number", "ts")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ble.Number(out.(map[string]any)["result"]); got != 20 {
		t.Fatalf("result %v", got)
	}
	if _, _, err := runSnippet(s, "doc.move(1, 2, 3)", "bad arg"); err == nil || err.Error() != "doc.move: argument 1 must be a string (line 1, column 5)" {
		t.Fatalf("error %v", err)
	}
	if _, _, err := runSnippet(s, "missing = 1", "strict"); err == nil || !strings.Contains(err.Error(), "missing is not defined") {
		t.Fatalf("strict mode: %v", err)
	}
}

func TestExecuteCopiesLinkedImagesIntoTheStore(t *testing.T) {
	s := plainSession(t)
	dir := s.Doc.Dir()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "crops"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "crops", "a.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runSnippet(s, "const f = doc.create('frame', {width: 50, height: 50}); doc.create('rectangle', {width: 20, height: 20, fill: {type: 'image', url: './crops/a.png'}}, f)", "link"); err != nil {
		t.Fatal(err)
	}
	b, _ := s.Doc.Bytes()
	if !strings.Contains(string(b), `"url":"assets/`) || strings.Contains(string(b), "crops") {
		t.Fatalf("fill still links the source: %s", b)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "assets")); err != nil || len(entries) != 1 {
		t.Fatalf("store holds %d files (%v)", len(entries), err)
	}
}

// One execute call allocates ids once, so its allocator can hand out an id
// that a clone or the snippet has taken since.
func TestSpecCompleterSkipsIDsTakenSinceItsAllocatorWasMade(t *testing.T) {
	d := ble.NewDocument()
	d.AddChild(nil, ble.NewNode("rectangle-1", "rectangle", nil))
	c := newSpecCompleter(d)
	offered := []string{"rectangle-1", "rectangle-2"}
	c.newID = func(string) string {
		id := offered[0]
		offered = offered[1:]
		return id
	}
	if id := c.id("rectangle"); id != "rectangle-2" {
		t.Fatalf("id = %s", id)
	}
}

func TestExecuteCreatesUniqueIDsAroundClonesAndNamedIDs(t *testing.T) {
	s := plainSession(t)
	out, _, err := runSnippet(s, `
const a = doc.create("rectangle", {width: 20});
const copy = doc.clone(a);
doc.create("rectangle", {id: "rectangle-3", width: 20});
return [a, copy, doc.create("rectangle", {width: 20}), doc.create("rectangle", {width: 20})]`, "ids")
	if err != nil {
		t.Fatal(err)
	}
	ids := out.(map[string]any)["result"].([]any)
	seen := map[any]bool{"rectangle-3": true}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("id %v given twice: %v", id, ids)
		}
		seen[id] = true
	}
}
