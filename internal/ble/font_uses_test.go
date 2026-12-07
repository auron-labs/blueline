package ble

import (
	"reflect"
	"strings"
	"testing"
)

const fontUsesDocument = `{
  "version":"1",
  "themes": {"mode": ["Light", "Dark"]},
  "variables": {
    "font.body": {"type": "string", "value": [
      {"value": "Inter", "theme": {"mode": "Light"}},
      {"value": "Nonexistent Mono", "theme": {"mode": "Dark"}}
    ]}
  },
  "children": [
    {"id": "a", "type": "text", "content": "A", "fontFamily": "$font.body"},
    {"id": "b", "type": "frame", "theme": {"mode": "Dark"}, "children": [
      {"id": "c", "type": "text", "content": "C", "fontFamily": "$font.body"},
      {"id": "d", "type": "note", "content": "D", "fontFamily": " inter "}
    ]},
    {"id": "e", "type": "text", "content": "E"},
    {"id": "f", "type": "rectangle", "fontFamily": "Ignored"}
  ]
}`

func TestFontUsesResolveTokensPerMode(t *testing.T) {
	d, err := Parse(strings.NewReader(fontUsesDocument), ".")
	if err != nil {
		t.Fatal(err)
	}
	want := []FontUse{
		{Family: "Inter", NodeIDs: []string{"a", "d"}},
		{Family: "Nonexistent Mono", NodeIDs: []string{"c"}},
	}
	if got := d.FontUses(); !reflect.DeepEqual(got, want) {
		t.Errorf("light default: got %+v want %+v", got, want)
	}

	d.ThemeOverride = Theme{"mode": "Dark"}
	want = []FontUse{
		{Family: "Nonexistent Mono", NodeIDs: []string{"a", "c"}},
		{Family: "inter", NodeIDs: []string{"d"}},
	}
	if got := d.FontUses(); !reflect.DeepEqual(got, want) {
		t.Errorf("dark override: got %+v want %+v", got, want)
	}
}

func TestFontUsesListInstanceTextUnderTheInstance(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
	  {"id":"card","type":"frame","reusable":true,"children":[
	    {"id":"title","type":"text","content":"T","fontFamily":"Card Sans"},
	    {"id":"body","type":"text","content":"B","fontFamily":"Card Sans"}
	  ]},
	  {"id":"screen","type":"frame","children":[
	    {"id":"one","type":"ref","ref":"card"},
	    {"id":"two","type":"ref","ref":"card","descendants":{"title":{"fontFamily":"Override Sans"}}}
	  ]}
	]}`), ".")
	if err != nil {
		t.Fatal(err)
	}
	want := []FontUse{
		{Family: "Card Sans", NodeIDs: []string{"title", "body", "one", "two"}},
		{Family: "Override Sans", NodeIDs: []string{"two"}},
	}
	if got := d.FontUses(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
}
