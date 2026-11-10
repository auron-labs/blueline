package tools

import "testing"

const textStyleDesign = `{"version":"2.22",
 "variables":{"type.caption.size":{"type":"number","value":12},"type.caption.family":{"type":"string","value":"Inter"},"color.ink":{"type":"color","value":"#111111"}},
 "penpoc":{"schemaVersion":1,"designSystem":{"title":"T","textStyles":{"caption":{"group":"Text","properties":{"fontSize":"$type.caption.size","fontFamily":"$type.caption.family"}}}}},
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
