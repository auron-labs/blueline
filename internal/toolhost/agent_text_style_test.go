package toolhost

import "testing"

const textStyleDesign = `{"version":"1",
 "variables":{"type.caption.size":{"type":"number","value":12},"type.caption.family":{"type":"string","value":"Inter"},"color.ink":{"type":"color","value":"#111111"}},
 "maquette":{"schemaVersion":1,"designSystem":{"title":"T","textStyles":{"caption":{"group":"Text","properties":{"fontSize":"$type.caption.size","fontFamily":"$type.caption.family"}}}}},
 "children":[{"id":"title","type":"text","content":"Hi","fontSize":30},{"id":"box","type":"frame","layout":"none"}]}`

func TestExecuteApplyTextStyleBindsTokens(t *testing.T) {
	f := newInspectFixtureFrom(t, textStyleDesign)
	f.editsOne(`doc.applyTextStyle("title", "caption")`)
	if got := f.mustExecute(`doc.get("title")`).(map[string]any); got["fontSize"] != "$type.caption.size" || got["fontFamily"] != "$type.caption.family" {
		t.Errorf("text style not bound: %v", got)
	}
	f.rejects(`doc.applyTextStyle("title", "nope")`, `available: caption`)
	f.rejects(`doc.applyTextStyle("box", "caption")`, "needs a text node")
	f.rejects(`doc.applyTextStyle("ghost", "caption")`, `no node "ghost"`)
}

func TestExecuteCreateTextStyleProp(t *testing.T) {
	f := newInspectFixtureFrom(t, textStyleDesign)
	id := f.mustExecute(`doc.createTree(null, {type: "text", content: "x", textStyle: "caption", fontSize: 20})`).(string)
	got := f.mustExecute(`doc.get("` + id + `")`).(map[string]any)
	if got["fontFamily"] != "$type.caption.family" || got["fontSize"] != 20.0 || got["textStyle"] != nil {
		t.Errorf("created text = %v", got)
	}
	f.rejects(`doc.create("text", {content: "x", textStyle: "nope"})`, "unknown text style")
	f.rejects(`doc.create("frame", {textStyle: "caption"})`, "text nodes only")
}

func TestExecuteTextStyleInInstanceOverrides(t *testing.T) {
	f := newInspectFixtureFrom(t, textStyleDesign)
	f.mustExecute(`doc.createTree(null, {type: "frame", id: "card", reusable: true, layout: "vertical", children: [
		{type: "text", id: "card-title", content: "Title"}, {type: "frame", id: "card-body", slot: []}]})`)
	got := f.mustExecute(`const created = doc.createTree(null, {type: "ref", ref: "card", descendants: {
			"card-title": {content: "Hello", textStyle: "caption"},
			"card-body": {children: [{type: "text", content: "Body", textStyle: "caption", fontSize: 20}]}}});
		const viaSet = doc.create("ref", {ref: "card"});
		doc.set(viaSet, "descendants", {"card-title": {textStyle: "caption"}});
		const viaOverride = doc.create("ref", {ref: "card"});
		doc.setOverride(viaOverride, "card-title", {textStyle: "caption", fontSize: 18});
		return {created: doc.get(created, "descendants"), set: doc.override(viaSet, "card-title"), override: doc.override(viaOverride, "card-title")}`).(map[string]any)
	created := got["created"].(map[string]any)
	title := created["card-title"].(map[string]any)
	body := created["card-body"].(map[string]any)["children"].([]any)[0].(map[string]any)
	set := got["set"].(map[string]any)
	override := got["override"].(map[string]any)
	if title["fontSize"] != "$type.caption.size" || body["fontFamily"] != "$type.caption.family" || body["fontSize"] != 20.0 ||
		set["fontSize"] != "$type.caption.size" || override["fontFamily"] != "$type.caption.family" || override["fontSize"] != 18.0 {
		t.Fatalf("text styles not bound in overrides: %v", got)
	}
	for _, spec := range []map[string]any{title, body, set, override} {
		if spec["textStyle"] != nil {
			t.Fatalf("textStyle kept in %v", spec)
		}
	}
	f.rejects(`doc.setOverride(doc.create("ref", {ref: "card"}), "card-body", {textStyle: "caption"})`, "text nodes only")
	f.rejects(`doc.createTree(null, {type: "ref", ref: "card", descendants: {"card-title": {textStyle: "nope"}}})`, "unknown text style")
}
