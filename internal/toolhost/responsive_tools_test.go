package toolhost

import (
	"blueline/internal/ble"
	"bytes"
	"testing"
)

const responsiveDesign = `{"version":"1",
 "variables":{"type.caption.size":{"type":"number","value":12},"color.ink":{"type":"color","value":"#111111"}},
 "blueline":{"schemaVersion":1,"designSystem":{"title":"T","textStyles":{"caption":{"group":"Text","properties":{"fontSize":"$type.caption.size","fill":"$color.ink"}}}}},
 "children":[{"type":"frame","id":"dashboard","width":200,"height":100,"layout":"horizontal","fill":"#FFFFFF","children":[
  {"type":"rectangle","id":"sidebar","width":50,"height":100,"fill":"#FF0000"},
  {"type":"frame","id":"content","width":"fill_container","height":"fill_container","layout":"none","fill":"#0000FF","children":[
   {"type":"text","id":"title","x":0,"y":0,"content":"Hi","fontSize":30,"fill":"#FFFFFF"}]}]}]}`

func TestExecuteDefinesBreakpointsAndScreenshotShowsThem(t *testing.T) {
	f := newInspectFixtureFrom(t, responsiveDesign)
	f.editsOne(`doc.setBreakpoint("dashboard", {id: "mobile", name: "Mobile", maxWidth: 120, previewWidth: 100, previewHeight: 80});
		doc.set("sidebar", "enabled", false, {breakpoint: "mobile"});
		doc.applyTextStyle("title", "caption", {breakpoint: "mobile"})`)

	list := f.mustExecute(`doc.breakpoints("dashboard")`).([]any)
	overrides := list[0].(map[string]any)["overrides"].(map[string]any)
	title := overrides["title"].(map[string]any)
	if overrides["sidebar"].(map[string]any)["enabled"] != false || title["fontSize"] != "$type.caption.size" || title["fill"] != nil {
		t.Fatalf("overrides = %v", overrides)
	}
	// The design itself keeps what was authored.
	if got := f.mustExecute(`[doc.get("sidebar", "enabled"), doc.get("title", "fontSize")]`).([]any); got[0] != nil || got[1] != 30.0 {
		t.Fatalf("base enabled, fontSize = %v", got)
	}

	red, blue := [3]uint8{255, 0, 0}, [3]uint8{0, 0, 255}
	before, depth := f.docBytes(), f.s.WS.UndoDepth()
	shot := func(args map[string]any, wantW, wantH int, wantLeft [3]uint8) {
		t.Helper()
		args["nodeId"], args["scale"] = "dashboard", 1
		w, h, px := decodePNG(t, f.screenshot(args))
		if w != wantW || h != wantH || px(10, 60) != wantLeft {
			t.Errorf("screenshot %v = %dx%d left %v, want %dx%d left %v", args, w, h, px(10, 60), wantW, wantH, wantLeft)
		}
	}
	shot(map[string]any{}, 200, 100, red)
	shot(map[string]any{"breakpoint": "mobile"}, 100, 80, blue)
	shot(map[string]any{"width": 110}, 110, 100, blue)
	shot(map[string]any{"width": 150}, 150, 100, red)
	shot(map[string]any{}, 200, 100, red)
	if !bytes.Equal(before, f.docBytes()) || f.s.WS.UndoDepth() != depth {
		t.Error("a screenshot at another size changed the design")
	}

	for _, args := range []map[string]any{
		{"width": 100},
		{"nodeId": "dashboard", "width": 0},
		{"nodeId": "dashboard", "width": 100, "breakpoint": "mobile"},
		{"nodeId": "dashboard", "breakpoint": "watch"},
	} {
		if res := f.screenshot(args); !res.IsError {
			t.Errorf("screenshot %v succeeded", args)
		}
	}

	f.rejects(`doc.set("sidebar", "width", 10, {breakpont: "mobile"})`, `unknown option "breakpont"`)
	f.rejects(`doc.set("sidebar", "fill", "#000000", {breakpoint: "mobile"})`, "cannot be overridden")
	f.rejects(`doc.setBreakpoint("dashboard", {id: "tablet", maxWidth: 150})`, "previewWidth")

	f.editsOne(`doc.set("sidebar", "enabled", null, {breakpoint: "mobile"})`)
	shot(map[string]any{"breakpoint": "mobile"}, 100, 80, red)
	f.editsOne(`doc.removeBreakpoint("dashboard", "mobile")`)
	if got := f.mustExecute(`doc.breakpoints("dashboard")`).([]any); len(got) != 0 {
		t.Errorf("breakpoints after removal = %v", got)
	}
}

func TestToolsSeeTheSavedDesignWhileABreakpointIsPreviewed(t *testing.T) {
	f := newInspectFixtureFrom(t, responsiveDesign)
	f.editsOne(`doc.setBreakpoint("dashboard", {id: "mobile", maxWidth: 120, previewWidth: 100, previewHeight: 80})`)
	f.editsOne(`doc.set("sidebar", "width", 20, {breakpoint: "mobile"})`)
	f.s.Doc.SetView("dashboard", ble.Viewport{Breakpoint: "mobile"})
	f.s.InvalidateLayout()

	got := f.mustExecute(`[doc.bounds("dashboard").width, doc.bounds("sidebar").width]`).([]any)
	if got[0] != 200.0 || got[1] != 50.0 {
		t.Errorf("bounds = %v, want the saved 200 and 50", got)
	}
	if w, _, _ := decodePNG(t, f.screenshot(map[string]any{"nodeId": "dashboard", "scale": 1})); w != 200 {
		t.Errorf("screenshot width = %d, want 200", w)
	}
	// The editor's preview is left as it was.
	e := f.s.FindPath("dashboard")
	if w := f.s.Layout().Boxes.At(e).W; w != 100 {
		t.Errorf("previewed width = %v, want 100", w)
	}

	id := f.mustExecute(`doc.clone("dashboard", {parent: null, x: 400})`).(string)
	list := f.mustExecute(`doc.breakpoints("` + id + `")`).([]any)
	if len(list) != 1 || len(list[0].(map[string]any)["overrides"].(map[string]any)) != 1 {
		t.Errorf("cloned screen's breakpoints = %v", list)
	}
}
