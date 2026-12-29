package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const inspectPath = "/p/inspect.ble"

// inspectFixture serves an empty design through the tool socket and an MCP
// client, as an external agent would reach it.
type inspectFixture struct {
	t  *testing.T
	cs *mcp.ClientSession
	s  *session.Session
}

func newInspectFixture(t *testing.T) *inspectFixture {
	t.Helper()
	return newInspectFixtureFrom(t, `{"version":"1","children":[]}`)
}

func newInspectFixtureFrom(t *testing.T, source string) *inspectFixture {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(source), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	h := newTestHost(map[string]*session.Session{inspectPath: s})
	return &inspectFixture{t: t, cs: connectMCP(t, h), s: s}
}

func (f *inspectFixture) execute(js string) (any, string) {
	f.t.Helper()
	res := callTool(f.t, f.cs, "execute", map[string]any{"filePath": inspectPath, "input": js, "description": "Inspect test"})
	text := resultText(f.t, res)
	if res.IsError {
		return nil, text
	}
	var out struct {
		Result any `json:"result"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		f.t.Fatalf("execute result %q: %v", text, err)
	}
	return out.Result, ""
}

func (f *inspectFixture) mustExecute(js string) any {
	f.t.Helper()
	out, errText := f.execute(js)
	if errText != "" {
		f.t.Fatalf("execute: %s\n%s", errText, js)
	}
	return out
}

func (f *inspectFixture) editsOne(js string) {
	f.t.Helper()
	before := f.s.WS.UndoDepth()
	f.mustExecute(js)
	if got := f.s.WS.UndoDepth() - before; got != 1 {
		f.t.Fatalf("%s\nadded %d undo steps, want 1", js, got)
	}
}

func (f *inspectFixture) rejects(js, wantInError string) {
	f.t.Helper()
	before, depth := f.docBytes(), f.s.WS.UndoDepth()
	_, errText := f.execute(js)
	if !strings.Contains(errText, wantInError) {
		f.t.Fatalf("%s\nerror %q, want mention of %q", js, errText, wantInError)
	}
	if string(f.docBytes()) != string(before) || f.s.WS.UndoDepth() != depth {
		f.t.Fatalf("%s\nrejected execute changed the design", js)
	}
}

func (f *inspectFixture) docBytes() []byte {
	b, err := f.s.Doc.Bytes()
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

func (f *inspectFixture) screenshot(args map[string]any) *mcp.CallToolResult {
	f.t.Helper()
	args["filePath"] = inspectPath
	return callTool(f.t, f.cs, "get_screenshot", args)
}

func decodePNG(t *testing.T, res *mcp.CallToolResult) (w, h int, px func(x, y int) [3]uint8) {
	t.Helper()
	if res.IsError {
		t.Fatalf("screenshot failed: %v", res.Content)
	}
	image, ok := res.Content[0].(*mcp.ImageContent)
	if !ok || image.MIMEType != "image/png" {
		t.Fatalf("first content = %#v, want image/png", res.Content[0])
	}
	img, err := png.Decode(bytes.NewReader(image.Data))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy(), func(x, y int) [3]uint8 {
		c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
		return [3]uint8{c.R, c.G, c.B}
	}
}

const twoFrames = `
	const a = doc.create("frame", {x: 0, y: 0, width: 200, height: 100, fill: "#FF0000"});
	const b = doc.create("frame", {x: 300, y: 50, width: 100, height: 100, fill: "#00FF00"});
	[a, b]`

func TestScreenshotRendersDocumentAndNode(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecute(twoFrames).([]any)

	w, h, px := decodePNG(t, f.screenshot(map[string]any{}))
	if w != 400 || h != 150 {
		t.Fatalf("whole design at default scale = %dx%d, want 400x150", w, h)
	}
	if got := px(100, 50); got != [3]uint8{255, 0, 0} {
		t.Errorf("first frame pixel = %v, want red", got)
	}

	res := f.screenshot(map[string]any{"nodeId": ids[1], "scale": 2})
	w, h, px = decodePNG(t, res)
	if w != 200 || h != 200 {
		t.Fatalf("node at scale 2 = %dx%d, want 200x200", w, h)
	}
	if got := px(100, 100); got != [3]uint8{0, 255, 0} {
		t.Errorf("node pixel = %v, want green", got)
	}
	var info struct {
		Width  int     `json:"width"`
		Height int     `json:"height"`
		Scale  float64 `json:"scale"`
		NodeID string  `json:"nodeId"`
	}
	if err := json.Unmarshal([]byte(res.Content[1].(*mcp.TextContent).Text), &info); err != nil || info.Width != 200 || info.Scale != 2 || info.NodeID != ids[1] {
		t.Errorf("details = %v (%v)", res.Content[1], err)
	}

	if w, _, _ := decodePNG(t, f.screenshot(map[string]any{"nodeId": ids[0], "scale": 100})); w != 800 {
		t.Errorf("scale is clamped to 4: width %d, want 800", w)
	}
	if before := f.s.WS.UndoDepth(); before != 1 {
		t.Errorf("screenshots changed the design: undo depth %d", before)
	}

	for name, args := range map[string]map[string]any{
		"unknown node": {"nodeId": "nope"},
		"bad scale":    {"scale": -1},
	} {
		if res := f.screenshot(args); !res.IsError {
			t.Errorf("%s: want an error, got %v", name, res.Content)
		}
	}
}

// Noise is drawn a pixel at a time, which takes far longer than painting: were
// it done on the UI thread, the app would hang for as long as the call takes.
func TestScreenshotLeavesTheUIThreadFreeWhileMakingPixels(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"grain","type":"rectangle","x":0,"y":0,"width":1000,"height":1000,"fill":"#7FA7C9",
  "effect":[{"type":"noise","size":2,"density":0.5,"color":"#00000080"},{"type":"noise","size":3,"density":0.5,"color":"#FFFFFF80"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHost(map[string]*session.Session{inspectPath: session.New(doc)})
	var busy time.Duration
	testEnv(h).dispatch = func(step func()) {
		start := time.Now()
		step()
		busy += time.Since(start)
	}
	start := time.Now()
	if _, err := h.Call("get_screenshot", json.RawMessage(`{"filePath":"`+inspectPath+`","nodeId":"grain"}`)); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); busy > took/2 {
		t.Errorf("the UI thread was busy for %v of the %v a screenshot took", busy, took)
	}
}

func TestExecuteBoundsAfterAutoLayout(t *testing.T) {
	f := newInspectFixture(t)
	out := f.mustExecute(`
		const col = doc.create("frame", {x: 100, y: 200, width: 200, height: 300, layout: "vertical", gap: 8, padding: 10});
		const first = doc.create("rectangle", {width: 100, height: 20}, col);
		const second = doc.create("rectangle", {width: "fill_container", height: 30}, col);
		({col: doc.bounds(col), second: doc.bounds(second), many: doc.bounds([first, second, "ghost"]), ghost: doc.bounds("ghost"), ids: [first, second]})`).(map[string]any)

	box := func(v any) [4]float64 {
		m := v.(map[string]any)
		return [4]float64{m["x"].(float64), m["y"].(float64), m["width"].(float64), m["height"].(float64)}
	}
	if got := box(out["col"]); got != [4]float64{100, 200, 200, 300} {
		t.Errorf("frame bounds = %v", got)
	}
	// Children flow inside the padding: x = 100+10, second.y = 200+10+20+8.
	if got := box(out["second"]); got != [4]float64{110, 238, 180, 30} {
		t.Errorf("auto layout child bounds = %v, want [110 238 180 30]", got)
	}
	many := out["many"].(map[string]any)
	ids := out["ids"].([]any)
	if got := box(many[ids[0].(string)]); got != [4]float64{110, 210, 100, 20} {
		t.Errorf("first child bounds = %v", got)
	}
	if many["ghost"] != nil || out["ghost"] != nil {
		t.Errorf("unknown ids should give null: %v %v", many["ghost"], out["ghost"])
	}
}

func TestExecuteReadsNodeProperties(t *testing.T) {
	f := newInspectFixture(t)
	out := f.mustExecute(`
		const p = doc.create("frame", {x: 4, name: "Panel", fill: "#112233"});
		const c = doc.create("text", {content: "Hi"}, p);
		({node: doc.get(p), fill: doc.get(p, "fill"), absent: doc.get(p, "stroke"), missing: doc.get("ghost"), kids: doc.get(p, "children"), child: c})`).(map[string]any)
	node := out["node"].(map[string]any)
	if node["type"] != "frame" || node["name"] != "Panel" || node["fill"] != "#112233" || node["x"] != 4.0 {
		t.Errorf("serialized node = %v", node)
	}
	if kids := node["children"].([]any); len(kids) != 1 || kids[0] != out["child"] {
		t.Errorf("children = %v", node["children"])
	}
	if out["kids"].([]any)[0] != out["child"] || out["fill"] != "#112233" || out["absent"] != nil || out["missing"] != nil {
		t.Errorf("reads: %v", out)
	}
}

func TestExecuteReadsFileNumbersAsNumbers(t *testing.T) {
	f := newInspectFixtureFrom(t, `{"version":"1","children":[{"type":"frame","id":"page","y":120,"padding":[8,16],"children":[]}]}`)
	got := jsonOf(t, f.mustExecute(`[doc.get("page", "y") + 10, doc.get("page").padding[1] + 1, doc.tree(null, 0, {props: ["y"]})[0].y + 1]`))
	if got != "[130,17,121]" {
		t.Errorf("arithmetic on stored numbers = %s", got)
	}
}

func TestExecuteChildrenNodesAndNamedTree(t *testing.T) {
	f := newInspectFixtureFrom(t, `{"version":"1","children":[
		{"type":"frame","id":"page","children":[{"type":"frame","id":"nav","children":[{"type":"text","id":"item","content":"Home"}]}]},
		{"type":"frame","id":"other"}]}`)
	got := jsonOf(t, f.mustExecute(`({top: doc.children(), page: doc.children("page"), all: doc.nodes(),
		tree: doc.tree({id: "page", depth: 0, props: ["type"]})})`))
	want := `{"all":["page","nav","item","other"],"page":["nav"],"top":["page","other"],"tree":{"childCount":1,"id":"page","type":"frame"}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if _, errText := f.execute(`doc.children("ghost")`); !strings.Contains(errText, `no node "ghost"`) {
		t.Errorf("unknown id: %q", errText)
	}
}

func TestExecuteClone(t *testing.T) {
	f := newInspectFixture(t)
	out := f.mustExecute(`
		const card = doc.create("frame", {name: "Card", reusable: true, x: 0, y: 0, width: 100, height: 50});
		doc.create("text", {content: "Hi"}, card);
		const page = doc.create("frame", {x: 0, y: 200, width: 300, height: 300});
		const deep = doc.clone(card, {x: 150});
		const shallow = doc.clone(card, {parent: page, children: false});
		({card, deep, shallow, page, order: doc.tree(null, 0).map(n => n.id),
			deepNode: doc.get(deep), deepKid: doc.get(doc.get(deep).children[0]), shallowNode: doc.get(shallow), pageKids: doc.get(page).children})`).(map[string]any)
	card, deep, shallow := out["card"], out["deep"], out["shallow"]
	if order := out["order"].([]any); len(order) != 3 || order[0] != card || order[1] != deep {
		t.Errorf("a clone goes after its original: %v", order)
	}
	deepNode := out["deepNode"].(map[string]any)
	if deepNode["x"] != 150.0 || deepNode["name"] != "Card" || deepNode["reusable"] != nil || len(deepNode["children"].([]any)) != 1 {
		t.Errorf("deep clone = %v", deepNode)
	}
	if kid := out["deepKid"].(map[string]any); kid["content"] != "Hi" {
		t.Errorf("deep clone child = %v", kid)
	}
	if node := out["shallowNode"].(map[string]any); node["children"] != nil || node["name"] != "Card" {
		t.Errorf("shallow clone = %v", node)
	}
	if kids := out["pageKids"].([]any); len(kids) != 1 || kids[0] != shallow {
		t.Errorf("clone into parent: %v", kids)
	}
}

func TestExecuteMoveReparentReorder(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecute(`
		const a = doc.create("frame", {x: 0, y: 0, width: 300, height: 300});
		const b = doc.create("frame", {x: 400, y: 0, width: 300, height: 300});
		const r1 = doc.create("rectangle", {x: 1, y: 1, width: 10, height: 10}, a);
		const r2 = doc.create("rectangle", {x: 2, y: 2, width: 10, height: 10}, a);
		const r3 = doc.create("rectangle", {x: 3, y: 3, width: 10, height: 10}, a);
		[a, b, r1, r2, r3]`).([]any)
	a, b, r1, r2, r3 := ids[0], ids[1], ids[2], ids[3], ids[4]
	children := func(id any) string {
		return jsonOf(t, f.mustExecute(`doc.get("`+id.(string)+`").children || []`))
	}

	f.editsOne(`doc.move("` + r1.(string) + `", 40, 50)`)
	if got := jsonOf(t, f.mustExecute(`[doc.get("`+r1.(string)+`","x"), doc.get("`+r1.(string)+`","y")]`)); got != "[40,50]" {
		t.Errorf("moved to %s", got)
	}

	f.editsOne(`doc.reorder("` + r3.(string) + `", 0)`)
	if got, want := children(a), jsonOf(t, []any{r3, r1, r2}); got != want {
		t.Errorf("after reorder %s, want %s", got, want)
	}

	f.editsOne(`doc.reparent("` + r2.(string) + `", "` + b.(string) + `")`)
	f.editsOne(`doc.reparent("` + r1.(string) + `", "` + b.(string) + `", 0)`)
	if got, want := children(b), jsonOf(t, []any{r1, r2}); got != want {
		t.Errorf("after reparent %s, want %s", got, want)
	}
	f.editsOne(`doc.reparent("` + r2.(string) + `", null)`)
	if bounds := f.mustExecute(`doc.bounds("` + r2.(string) + `")`).(map[string]any); bounds["x"] != 2.0 {
		t.Errorf("top-level node bounds = %v", bounds)
	}

	f.rejects(`doc.reparent("`+a.(string)+`", "`+r3.(string)+`")`, "descendant")
	f.rejects(`doc.reparent("`+a.(string)+`", "`+a.(string)+`")`, "itself")
	f.rejects(`doc.reparent("ghost", null)`, "no node")
	f.rejects(`doc.reorder("`+r3.(string)+`", "first")`, "integer")
	f.rejects(`doc.move("`+r3.(string)+`", 1)`, "numeric")
	f.rejects(`doc.move("`+r3.(string)+`", 1, NaN)`, "non-finite")

	// Undo reverses one helper call at a time.
	before := f.s.WS.UndoDepth()
	f.s.WS.Undo()
	if f.s.WS.UndoDepth() != before-1 || !strings.Contains(children(b), r2.(string)) {
		t.Errorf("undo of the last reparent: depth %d, b children %s", f.s.WS.UndoDepth(), children(b))
	}
}

func TestExecuteInstanceOverrides(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecute(`
		const button = doc.create("frame", {reusable: true, width: 120, height: 40});
		const label = doc.create("text", {content: "Button"}, button);
		const card = doc.create("frame", {reusable: true, width: 300, height: 200});
		const action = doc.create("ref", {ref: button}, card);
		const inst = doc.create("ref", {ref: card, x: 10, y: 10});
		[inst, label, action]`).([]any)
	inst, label, action := ids[0].(string), ids[1].(string), ids[2].(string)
	nested := action + "/" + label

	listed := jsonOf(t, f.mustExecute(`doc.descendants("`+inst+`").map(d => d.path)`))
	if want := jsonOf(t, []string{action, nested}); listed != want {
		t.Errorf("descendants = %s, want %s", listed, want)
	}

	f.editsOne(`doc.setOverride("` + inst + `", "` + nested + `", {content: "Continue", fontSize: 20})`)
	f.editsOne(`doc.setOverride("` + inst + `", "` + nested + `", {fontWeight: "700"})`)
	if got := jsonOf(t, f.mustExecute(`doc.override("`+inst+`", "`+nested+`")`)); got != `{"content":"Continue","fontSize":20,"fontWeight":"700"}` {
		t.Errorf("override = %s", got)
	}
	f.s.InvalidateLayout()
	e := f.s.Layout().Find(inst + "/" + action + "/" + label)
	if e == nil || e.Node.Str("content") != "Continue" {
		t.Fatalf("instance renders the override: %v", e)
	}

	// The instance's nested descendants are laid out and addressable by override path.
	nestedBox := f.mustExecute(`doc.bounds("` + inst + `/` + nested + `")`).(map[string]any)
	if nestedBox["width"].(float64) <= 0 || f.mustExecute(`doc.bounds("`+inst+`/ghost")`) != nil {
		t.Errorf("bounds through the instance: %v", nestedBox)
	}
	if res := f.screenshot(map[string]any{"nodeId": inst + "/" + nested}); res.IsError {
		t.Errorf("screenshot of an instance descendant: %v", res.Content)
	}

	f.rejects(`doc.setOverride("`+inst+`", "ghost", {content: "x"})`, "no descendant")
	f.rejects(`doc.setOverride("`+inst+`", "`+nested+`", {type: "frame"})`, "cannot set")
	f.rejects(`doc.setOverride("`+label+`", "x", {content: "x"})`, "not a component instance")

	f.editsOne(`doc.clearOverride("` + inst + `", "` + nested + `", "fontSize", "fontWeight")`)
	if got := jsonOf(t, f.mustExecute(`doc.override("`+inst+`", "`+nested+`")`)); got != `{"content":"Continue"}` {
		t.Errorf("after clearing properties: %s", got)
	}
	f.editsOne(`doc.clearOverride("` + inst + `", "` + nested + `")`)
	if f.mustExecute(`doc.override("`+inst+`", "`+nested+`")`) != nil || f.mustExecute(`doc.get("`+inst+`", "descendants")`) != nil {
		t.Error("cleared override remains")
	}
}

func TestExecuteDescriptionLabelsUndoStep(t *testing.T) {
	f := newInspectFixture(t)
	f.mustExecute(`doc.create("frame", {width: 10, height: 10})`)
	if got := f.s.WS.UndoLabel(); got != "Inspect test" {
		t.Errorf("undo label = %q, want the call's description", got)
	}
}

func TestScreenshotOpensClosedDesign(t *testing.T) {
	call, _, h := projectToolsFixture(t)
	created, errText := call("create_design", map[string]any{"name": "Closed"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := created["filePath"].(string)
	if _, errText := call("execute", map[string]any{"filePath": path, "input": `doc.create("frame", {width: 50, height: 40})`}); errText != "" {
		t.Fatal(errText)
	}
	save, ok := h.sessions[path]
	if !ok {
		t.Fatal("design not open")
	}
	if err := save.Save(); err != nil {
		t.Fatal(err)
	}
	delete(h.sessions, path) // the user closed the tab

	got, err := h.Call("get_screenshot", json.RawMessage(`{"filePath":`+jsonOf(t, path)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if res := got.(*ImageResult); res.Info["width"] != 50 || res.Info["height"] != 40 {
		t.Errorf("screenshot info = %v", res.Info)
	}
	if h.sessions[path] == nil {
		t.Error("get_screenshot did not open the closed design")
	}
}

func TestExecuteReturnsTopLevelReturnAndLastExpression(t *testing.T) {
	f := newInspectFixture(t)
	if got := f.mustExecute(`const a = 2; return a * 3;`); got != float64(6) {
		t.Fatalf("return: %v", got)
	}
	if got := f.mustExecute(`const a = 2; a * 4`); got != float64(8) {
		t.Fatalf("last expression: %v", got)
	}
}

func TestExecuteSyntaxErrorHasOnePrefix(t *testing.T) {
	f := newInspectFixture(t)
	_, errText := f.execute(`var (`)
	if !strings.HasPrefix(errText, "SyntaxError: Unexpected") || strings.Contains(errText, "SyntaxError: SyntaxError") {
		t.Fatalf("error: %q", errText)
	}
}

func (f *inspectFixture) failExecute(js string) string {
	f.t.Helper()
	_, errText := f.execute(js)
	m := regexp.MustCompile(`editId "([^"]+)"`).FindStringSubmatch(errText)
	if m == nil {
		f.t.Fatalf("no editId in %q", errText)
	}
	return m[1]
}

func (f *inspectFixture) retry(args map[string]any) (any, string) {
	f.t.Helper()
	args["filePath"] = inspectPath
	res := callTool(f.t, f.cs, "execute", args)
	text := resultText(f.t, res)
	if res.IsError {
		return nil, text
	}
	var out struct {
		Result any `json:"result"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		f.t.Fatal(err)
	}
	return out.Result, ""
}

func TestExecuteEditsRetryPatchesFailedSnippet(t *testing.T) {
	f := newInspectFixture(t)
	id := f.failExecute(`doc.create("frame", {width: 10, height: 10}); return missing + 1;`)
	if n := f.s.Doc.NodeCount(); n != 0 {
		t.Fatalf("failed call committed %d nodes", n)
	}
	// A patch that still fails keeps the patched snippet under the same editId.
	_, errText := f.retry(map[string]any{"editId": id, "edits": []map[string]any{{"find": "missing + 1", "replace": "other"}}})
	if !strings.Contains(errText, "other is not defined") || !strings.Contains(errText, `editId "`+id+`"`) {
		t.Fatalf("second failure: %q", errText)
	}
	got, errText := f.retry(map[string]any{"editId": id, "edits": []map[string]any{{"find": "other", "replace": "7"}}})
	if errText != "" || got != float64(7) {
		t.Fatalf("retry: %v %q", got, errText)
	}
	if n := f.s.Doc.NodeCount(); n != 1 {
		t.Fatalf("nodes: %d", n)
	}
	if _, errText := f.retry(map[string]any{"editId": id, "edits": []map[string]any{{"find": "7", "replace": "8"}}}); !strings.Contains(errText, "unknown editId") {
		t.Fatalf("editId reuse after success: %q", errText)
	}
}

func TestExecuteEditsContract(t *testing.T) {
	f := newInspectFixture(t)
	id := f.failExecute(`const a = 1; const b = 1; nope();`)
	edit := func(find, replace string, all bool) []map[string]any {
		return []map[string]any{{"find": find, "replace": replace, "all": all}}
	}
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown id", map[string]any{"editId": "nope", "edits": edit("a", "b", false)}, "unknown editId"},
		{"no match", map[string]any{"editId": id, "edits": edit("zzz", "b", false)}, "does not match"},
		{"multiple matches", map[string]any{"editId": id, "edits": edit("= 1", "= 2", false)}, "matches 2 times"},
		{"editId with input", map[string]any{"editId": id, "input": "1", "edits": edit("nope", "1", false)}, "must not be sent with input"},
		{"edits without editId", map[string]any{"edits": edit("nope", "1", false)}, "requires the editId"},
	}
	for _, c := range cases {
		if _, errText := f.retry(c.args); !strings.Contains(errText, c.want) {
			t.Errorf("%s: %q", c.name, errText)
		}
	}
	// A rejected patch leaves the stored snippet intact; `all` replaces every match.
	got, errText := f.retry(map[string]any{"editId": id, "edits": []map[string]any{{"find": "= 1", "replace": "= 2", "all": true}, {"find": "nope();", "replace": "return a + b;"}}})
	if errText != "" || got != float64(4) {
		t.Fatalf("patched: %v %q", got, errText)
	}
}

func TestExecuteRejectsStrokeWithoutSchemaShape(t *testing.T) {
	f := newInspectFixture(t)
	for _, js := range []string{
		`doc.create("rectangle", {width: 10, height: 10, stroke: {fill: "#000000", thickness: 1}})`,
		`const id = doc.create("rectangle", {width: 10, height: 10}); doc.set(id, "stroke", [{fill: "#000000"}])`,
	} {
		if _, errText := f.execute(js); !strings.Contains(errText, "strokeWidth") {
			t.Errorf("%s: error = %q, want guidance naming strokeWidth", js, errText)
		}
	}
	if got := len(f.s.Doc.Children); got != 0 {
		t.Errorf("rejected strokes left %d nodes", got)
	}
	if _, errText := f.execute(`doc.create("rectangle", {width: 10, height: 10, stroke: {type: "color", color: "#000000"}, strokeWidth: 2})`); errText != "" {
		t.Errorf("schema stroke rejected: %s", errText)
	}
}

func TestExecuteTreeLimitsDepth(t *testing.T) {
	f := newInspectFixture(t)
	result, errText := f.execute(`
		const a = doc.create("frame", {name: "Page", width: 100, height: 100});
		const b = doc.create("frame", {width: 100, height: 100}, a);
		const c = doc.create("frame", {width: 100, height: 100}, b);
		doc.create("text", {content: "Hello"}, c);
		return {shallow: doc.tree(a, 1), whole: doc.tree(null, 3), deep: doc.tree(c, 1)};`)
	if errText != "" {
		t.Fatal(errText)
	}
	got := result.(map[string]any)
	shallow := got["shallow"].(map[string]any)
	if shallow["name"] != "Page" {
		t.Errorf("name = %v", shallow["name"])
	}
	child := shallow["children"].([]any)[0].(map[string]any)
	if child["childCount"] != 1. || child["children"] != nil {
		t.Errorf("child past the depth = %v", child)
	}
	if roots := got["whole"].([]any); len(roots) != 1 {
		t.Errorf("whole design has %d roots", len(roots))
	}
	text := got["deep"].(map[string]any)["children"].([]any)[0].(map[string]any)
	if text["content"] != "Hello" {
		t.Errorf("text entry = %v", text)
	}
}

func TestExecuteResizeHeightMovesFixedAncestors(t *testing.T) {
	f := newInspectFixture(t)
	result, errText := f.execute(`
		const page = doc.create("frame", {width: 100, height: 500});
		const hug = doc.create("frame", {width: 100, layout: "vertical"}, page);
		const card = doc.create("frame", {width: 100, height: 200}, hug);
		const changed = doc.resizeHeight(card, 260);
		return {changed, page: doc.get(page, "height"), card: doc.get(card, "height"), hug: doc.get(hug, "height") ?? null};`)
	if errText != "" {
		t.Fatal(errText)
	}
	got := result.(map[string]any)
	if got["page"] != 560. || got["card"] != 260. || got["hug"] != nil || len(got["changed"].([]any)) != 2 {
		t.Errorf("after resize: %v", got)
	}
}

func TestExecuteSimplifyRemovesWrappers(t *testing.T) {
	f := newInspectFixture(t)
	result, errText := f.execute(`
		const page = doc.create("frame", {width: 200, layout: "vertical", gap: 8});
		const wrapper = doc.create("frame", {layout: "vertical"}, page);
		const label = doc.create("text", {content: "Hi"}, wrapper);
		const before = doc.bounds(label);
		const removed = doc.simplify(page);
		return {removed, wrapper, before, after: doc.bounds(label), parent: doc.children(page)};`)
	if errText != "" {
		t.Fatal(errText)
	}
	got := result.(map[string]any)
	if removed := got["removed"].([]any); len(removed) != 1 || removed[0] != got["wrapper"] {
		t.Errorf("removed %v, want the wrapper %v", removed, got["wrapper"])
	}
	if !reflect.DeepEqual(got["before"], got["after"]) {
		t.Errorf("label moved from %v to %v", got["before"], got["after"])
	}
	if len(got["parent"].([]any)) != 1 {
		t.Errorf("page children = %v", got["parent"])
	}
}

func TestAgentCreatesAndFillsSlots(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecuteOne(`
		const card = doc.create("frame", {reusable: true, width: 200, height: 200});
		const body = doc.create("frame", {width: 100, height: 50}, card);
		const button = doc.create("frame", {reusable: true, width: 80, height: 30});
		doc.set(body, "slot", [button]);
		const inst = doc.create("ref", {ref: card, x: 400, y: 0});
		return {card, body, button, inst};`)
	f.s.InvalidateLayout()
	card, body, button := ids["card"], ids["body"], ids["button"]
	if got, ok := session.SlotSuggestions(f.s.FindPath(card + "/" + body)); !ok || len(got) != 1 || got[0] != button {
		t.Fatalf("slot created by execute = %v, %v", got, ok)
	}
	f.editsOne(`doc.set("` + body + `", "slot", false)`)
	f.s.InvalidateLayout()
	if _, ok := session.SlotSuggestions(f.s.FindPath(card + "/" + body)); ok {
		t.Fatal("slot: false left the frame a slot")
	}
}

func (f *inspectFixture) mustExecuteOne(js string) map[string]string {
	f.t.Helper()
	before := f.s.WS.UndoDepth()
	raw, _ := f.mustExecute(js).(map[string]any)
	if got := f.s.WS.UndoDepth() - before; got != 1 {
		f.t.Fatalf("added %d undo steps, want 1", got)
	}
	out := map[string]string{}
	for k, v := range raw {
		out[k], _ = v.(string)
	}
	return out
}

func TestAgentsCombineAndOutlineThroughExecute(t *testing.T) {
	f := newInspectFixture(t)
	f.mustExecute(`doc.create("rectangle", {x: 0, y: 0, width: 100, height: 100, fill: "#FF0000"}); doc.create("ellipse", {x: 50, y: 0, width: 100, height: 100, fill: "#00FF00"})`)
	var ids []string
	f.s.Doc.EachNode(func(n *ble.Node) bool { ids = append(ids, n.ID); return true })
	f.editsOne(`const id = doc.boolean("union", ["` + ids[0] + `", "` + ids[1] + `"]); doc.set(id, "stroke", "#000000"); doc.outlineStroke(id)`)
	var types []string
	f.s.Doc.EachNode(func(n *ble.Node) bool { types = append(types, n.Type); return true })
	if strings.Join(types, " ") != "path path" {
		t.Fatalf("types after union and outline = %v", types)
	}
	f.rejects(`doc.boolean("union", ["nothing", "nowhere"])`, "no node")
	f.rejects(`doc.boolean("blend", ["`+ids[0]+`"])`, "unknown boolean operation")
}

func TestAgentSubtractRendersAHoleInTheScreenshot(t *testing.T) {
	f := newInspectFixture(t)
	f.editsOne(`const page = doc.create("frame", {x: 0, y: 0, width: 200, height: 200, layout: "none", fill: "#FFFFFF"});
	  const disc = doc.create("ellipse", {x: 20, y: 20, width: 160, height: 160, fill: "#FF0000"}, page);
	  const hole = doc.create("ellipse", {x: 60, y: 60, width: 80, height: 80, fill: "#0000FF"}, page);
	  doc.boolean("subtract", [disc, hole])`)
	_, _, px := decodePNG(t, f.screenshot(map[string]any{}))
	if got := px(100, 40); got != [3]uint8{255, 0, 0} {
		t.Errorf("ring pixel = %v, want red", got)
	}
	if got := px(100, 100); got != [3]uint8{255, 255, 255} {
		t.Errorf("hole pixel = %v, want the page", got)
	}
}

func TestExecuteMakeComponentOrigin(t *testing.T) {
	f := newInspectFixture(t)
	got := f.mustExecute(`
		const a = doc.create("frame", {width: 100, height: 40});
		doc.set(a, "reusable", true);
		const b = doc.create("frame", {reusable: true, width: 100, height: 40});
		const ia = doc.create("ref", {ref: a, x: 0, y: 100});
		const ib = doc.create("ref", {ref: b, x: 0, y: 200});
		[doc.get(a, "reusable"), doc.get(b, "reusable"), doc.get(ia, "ref") === a, doc.get(ib, "ref") === b]`)
	if want := jsonOf(t, []any{true, true, true, true}); jsonOf(t, got) != want {
		t.Errorf("component origins and instances = %s, want %s", jsonOf(t, got), want)
	}
}

func TestExecuteTreeProps(t *testing.T) {
	f := newInspectFixture(t)
	got := f.mustExecute(`
		const a = doc.create("frame", {name: "Page", width: 100, height: 100, fill: "#ffffff", gap: 4});
		doc.create("rectangle", {width: 10, height: 10, fill: "#000000"}, a);
		return {listed: doc.tree(a, 1, {props: ["fill", "gap", "missing"]}), all: doc.tree(a, 1, {props: true}), plain: doc.tree(a, 1)};`).(map[string]any)
	listed := got["listed"].(map[string]any)
	child := listed["children"].([]any)[0].(map[string]any)
	if listed["fill"] != "#ffffff" || listed["gap"] != 4. || listed["missing"] != nil || child["fill"] != "#000000" || child["gap"] != nil {
		t.Errorf("listed props = %v", listed)
	}
	all := got["all"].(map[string]any)
	if all["width"] != 100. || all["children"] == nil || len(all["children"].([]any)[0].(map[string]any)) < 4 {
		t.Errorf("all props = %v", all)
	}
	if plain := got["plain"].(map[string]any); plain["fill"] != nil {
		t.Errorf("default tree carries props: %v", plain)
	}
}

func TestExecuteScaleScalesContentsAndReturnsBounds(t *testing.T) {
	f := newInspectFixture(t)
	got := f.mustExecute(`
		const a = doc.create("frame", {x: 100, y: 50, width: 100, height: 40, layout: "none"});
		const r = doc.create("rectangle", {x: 10, y: 10, width: 20, height: 10, fill: "$unscaled"}, a);
		const box = doc.scale(a, 2);
		const centred = doc.scale([a], 0.5, {anchor: "center"});
		return {a, box, centred};`).(map[string]any)
	box := got["box"].(map[string]any)
	if box["x"] != 100. || box["y"] != 50. || box["width"] != 200. || box["height"] != 80. {
		t.Errorf("scaled bounds = %v", box)
	}
	centred := got["centred"].(map[string]any)[got["a"].(string)].(map[string]any)
	if centred["width"] != 100. || centred["x"] != 150. {
		t.Errorf("centred bounds = %v", centred)
	}
	f.rejects(`doc.scale("ghost", 2)`, "ghost")
	f.rejects(`doc.scale("`+got["a"].(string)+`", 0)`, "positive")
}

func TestExecuteApplyTextStyleCanKeepFill(t *testing.T) {
	f := newInspectFixtureFrom(t, strings.Replace(textStyleDesign, `"fontFamily":"$type.caption.family"`, `"fontFamily":"$type.caption.family","fill":"$color.ink"`, 1))
	f.editsOne(`doc.set("title", "fill", "#ff0000"); doc.applyTextStyle("title", "caption", {fill: false})`)
	if got := f.mustExecute(`doc.get("title")`).(map[string]any); got["fill"] != "#ff0000" || got["fontSize"] != "$type.caption.size" {
		t.Errorf("fill:false changed the fill or skipped the rest: %v", got)
	}
	f.editsOne(`doc.applyTextStyle("title", "caption")`)
	if got := f.mustExecute(`doc.get("title", "fill")`); got != "$color.ink" {
		t.Errorf("default applyTextStyle fill = %v", got)
	}
}

func (f *inspectFixture) executeFile(content string, extra map[string]any) (any, string) {
	f.t.Helper()
	path := filepath.Join(f.t.TempDir(), "snippet.js")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	args := map[string]any{"inputFile": path}
	maps.Copy(args, extra)
	return f.retry(args)
}

func TestExecuteInputFile(t *testing.T) {
	f := newInspectFixture(t)
	if got, errText := f.executeFile(`return 2 * 3;`, nil); errText != "" || got != float64(6) {
		t.Fatalf("inputFile: %v %q", got, errText)
	}

	// A failed file snippet is patched through editId and edits.
	_, errText := f.executeFile(`doc.create("frame", {width: 10, height: 10}); return missing + 1;`, nil)
	m := regexp.MustCompile(`editId "([^"]+)"`).FindStringSubmatch(errText)
	if m == nil {
		t.Fatalf("no editId in %q", errText)
	}
	got, errText := f.retry(map[string]any{"editId": m[1], "edits": []map[string]any{{"find": "missing + 1", "replace": "7"}}})
	if errText != "" || got != float64(7) {
		t.Fatalf("retry: %v %q", got, errText)
	}

	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"relative":    {map[string]any{"inputFile": "snippet.js"}, "absolute"},
		"unreadable":  {map[string]any{"inputFile": filepath.Join(t.TempDir(), "gone.js")}, "read inputFile"},
		"with input":  {map[string]any{"inputFile": "/x.js", "input": "1"}, "input and inputFile"},
		"with editId": {map[string]any{"inputFile": "/x.js", "editId": "edit-1"}, "editId must not be sent with inputFile"},
	} {
		if _, errText := f.retry(tc.args); !strings.Contains(errText, "execute:") || !strings.Contains(errText, tc.want) {
			t.Errorf("%s: %q", name, errText)
		}
	}
	if _, errText := f.executeFile("", nil); !strings.Contains(errText, "empty") {
		t.Errorf("empty file: %q", errText)
	}
}
