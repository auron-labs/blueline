package pen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeLibrary(t *testing.T, dir, name string) string {
	t.Helper()
	lib := NewDesignSystem(name)
	lib.AddChild(nil, &Node{ID: "button", Type: "frame", Props: map[string]any{"reusable": true, "width": 100, "height": 40}})
	lib.Variables = map[string]*Variable{
		"color.old": {Type: "color", Value: "#112233"},
		"color.new": {Type: "color", Value: "#445566"},
	}
	data, err := lib.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".lib.pen")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const consumerSource = `{"version":"2.22",
 "imports":{"brand":"Brand.lib.pen","other":"Other.lib.pen","legacy":"Brand.lib.pen"},
 "variables":{"accent":{"type":"color","value":"$brand:color.old"},"color.old":{"type":"color","value":"#000000"}},
 "children":[
  {"id":"card","type":"rectangle","width":10,"height":10,"fill":"$brand:color.old","stroke":{"fill":"$brand:color.old","thickness":1},
   "children":[{"id":"label","type":"text","content":"Hi","fill":["$brand:color.old","$brand:color.new"]}]},
  {"id":"inst","type":"ref","ref":"brand:button","descendants":{"label":{"fill":"$brand:color.old"}}},
  {"id":"viaLegacy","type":"rectangle","width":4,"height":4,"fill":"$legacy:color.old"},
  {"id":"otherLib","type":"rectangle","width":4,"height":4,"fill":"$other:color.old"},
  {"id":"local","type":"rectangle","width":4,"height":4,"fill":"$color.old"}
 ]}`

func parseConsumer(t *testing.T) (*Document, string) {
	t.Helper()
	dir := t.TempDir()
	system := writeLibrary(t, dir, "Brand")
	writeLibrary(t, dir, "Other")
	d, err := Parse(strings.NewReader(consumerSource), dir)
	if err != nil {
		t.Fatal(err)
	}
	return d, system
}

func TestImportAliasesFindsEveryNameForTheSystem(t *testing.T) {
	d, system := parseConsumer(t)
	if got := d.ImportAliases(system); !reflect.DeepEqual(got, []string{"brand", "legacy"}) {
		t.Fatalf("aliases %v", got)
	}
	if got := d.ImportAliases(filepath.Join(filepath.Dir(system), "Missing.lib.pen")); len(got) != 0 {
		t.Fatalf("aliases of a library it does not import: %v", got)
	}
}

func TestRenameQualifiedRefsRewritesOnlyTheAliasedToken(t *testing.T) {
	d, _ := parseConsumer(t)
	if use := d.QualifiedUses("brand", "color.old"); use.Nodes != 3 || use.Variables != 1 {
		t.Fatalf("uses before: %+v", use)
	}

	use := d.RenameQualifiedRefs("brand", "color.old", "color.primary")
	if use.Nodes != 3 || use.Variables != 1 {
		t.Fatalf("rewrote %+v", use)
	}

	card := d.Find("card")
	if card.Props["fill"] != "$brand:color.primary" {
		t.Errorf("fill %v", card.Props["fill"])
	}
	if stroke := card.Props["stroke"].(map[string]any); stroke["fill"] != "$brand:color.primary" {
		t.Errorf("stroke %v", stroke)
	}
	if fills := d.Find("label").Props["fill"].([]any); fills[0] != "$brand:color.primary" || fills[1] != "$brand:color.new" {
		t.Errorf("text fills %v", fills)
	}
	if descendants := d.Find("inst").Props["descendants"].(map[string]any); descendants["label"].(map[string]any)["fill"] != "$brand:color.primary" {
		t.Errorf("instance override %v", descendants)
	}
	if d.Variables["accent"].Value != "$brand:color.primary" {
		t.Errorf("local variable alias %v", d.Variables["accent"].Value)
	}

	// Another alias, another library and a same-named local token are not the token.
	if d.Find("viaLegacy").Props["fill"] != "$legacy:color.old" || d.Find("otherLib").Props["fill"] != "$other:color.old" ||
		d.Find("local").Props["fill"] != "$color.old" || d.Variables["color.old"].Value != "#000000" {
		t.Error("a binding that is not $brand:color.old changed")
	}
	if d.Find("inst").Props["ref"] != "brand:button" {
		t.Error("the component reference changed")
	}
	if use := d.QualifiedUses("brand", "color.old"); use.Total() != 0 {
		t.Errorf("uses after: %+v", use)
	}
}

func TestRenameQualifiedRefsHandlesEachAliasOfTheSameSystem(t *testing.T) {
	d, system := parseConsumer(t)
	for _, alias := range d.ImportAliases(system) {
		d.RenameQualifiedRefs(alias, "color.old", "color.primary")
	}
	if d.Find("viaLegacy").Props["fill"] != "$legacy:color.primary" {
		t.Errorf("legacy alias %v", d.Find("viaLegacy").Props["fill"])
	}
}
