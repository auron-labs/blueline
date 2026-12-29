package ble

import (
	"slices"
	"strings"
	"testing"
)

// responsiveDoc is a dashboard with a sidebar and a row of two cards, and a
// menu button that only the narrowest width shows.
const responsiveDoc = `{"version":"1",
"variables":{"tight":{"type":"number","value":12}},
"children":[
 {"type":"frame","id":"badge","reusable":true,"x":2000,"width":40,"height":20},
 {"type":"frame","id":"dashboard","width":1200,"height":800,"layout":"horizontal","children":[
  {"type":"frame","id":"sidebar","width":240,"height":"fill_container"},
  {"type":"frame","id":"content","width":"fill_container","height":"fill_container","layout":"vertical","padding":40,"children":[
   {"type":"ref","id":"menu","ref":"badge","enabled":false},
   {"type":"frame","id":"stats","width":"fill_container","height":"fit_content","gap":32,"children":[
    {"type":"rectangle","id":"first","width":"fill_container","height":100},
    {"type":"rectangle","id":"second","width":"fill_container","height":100}]}]}]}],
"blueline":{"schemaVersion":1,"responsive":{"dashboard":{"breakpoints":[
 {"id":"mobile","maxWidth":767,"previewWidth":390,"previewHeight":844,"overrides":{
  "sidebar":{"enabled":false},
  "content":{"padding":16},
  "menu":{"enabled":true,"width":60},
  "stats":{"layout":"vertical","gap":"$tight","childOrder":["second","first"]}}},
 {"id":"tablet","maxWidth":1023,"previewWidth":768,"previewHeight":1024,"overrides":{
  "sidebar":{"width":72},
  "content":{"padding":24}}}]}}}}`

func parseResponsive(t *testing.T) *Document {
	t.Helper()
	d, err := Parse(strings.NewReader(responsiveDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func boxOf(t *testing.T, laid *LaidOut, id string) Rect {
	t.Helper()
	e := laid.Find(id)
	if e == nil {
		t.Fatalf("no laid out layer %q", id)
	}
	return laid.Boxes.At(e)
}

func checkBoxes(t *testing.T, d *Document, want map[string]Rect) {
	t.Helper()
	laid := d.Layout(nil)
	for id, box := range want {
		if got := boxOf(t, laid, id); got != box {
			t.Errorf("%s = %+v, want %+v", id, got, box)
		}
	}
}

func TestBreakpointsCascadeFromTheWidest(t *testing.T) {
	d := parseResponsive(t)
	saved, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	// The hidden menu takes no space on the desktop design.
	checkBoxes(t, d, map[string]Rect{
		"sidebar": {W: 240, H: 800},
		"content": {X: 240, W: 960, H: 800},
		"stats":   {X: 280, Y: 40, W: 880, H: 100},
		"second":  {X: 736, Y: 40, W: 424, H: 100},
	})
	for _, c := range []struct {
		name       string
		breakpoint string
		width      float64
		want       map[string]Rect
	}{
		{"wider than every breakpoint", "", 1100, map[string]Rect{"dashboard": {W: 1100, H: 800}, "sidebar": {W: 240, H: 800}}},
		{"tablet preview", "tablet", 0, map[string]Rect{
			"dashboard": {W: 768, H: 1024},
			"sidebar":   {W: 72, H: 1024},
			"stats":     {X: 96, Y: 24, W: 648, H: 100},
		}},
		{"at the maximum", "", 1023, map[string]Rect{"sidebar": {W: 72, H: 800}}},
		// Mobile keeps the tablet's 72 wide sidebar hidden, adds its own
		// padding, order and direction, and resolves the token.
		{"mobile preview", "mobile", 0, map[string]Rect{
			"dashboard": {W: 390, H: 844},
			"content":   {W: 390, H: 844},
			"menu":      {X: 16, Y: 16, W: 60, H: 20},
			"stats":     {X: 16, Y: 36, W: 358, H: 212},
			"second":    {X: 16, Y: 36, W: 358, H: 100},
			"first":     {X: 16, Y: 148, W: 358, H: 100},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			view := parseResponsive(t)
			if err := view.ShowScreen("dashboard", c.breakpoint, c.width); err != nil {
				t.Fatal(err)
			}
			checkBoxes(t, view, c.want)
		})
	}
	if err := d.ShowScreen("dashboard", "mobile", 0); err != nil {
		t.Fatal(err)
	}
	d.Layout(nil)
	if got, _ := d.Bytes(); string(got) != string(saved) {
		t.Errorf("laying out at a breakpoint rewrote the design:\n%s", got)
	}
}

func TestShowScreenRejectsWhatItCannotShow(t *testing.T) {
	d := parseResponsive(t)
	for _, c := range []struct {
		screen, breakpoint string
		width              float64
		want               string
	}{
		{"sidebar", "", 400, "not a top-level frame"},
		{"dashboard", "watch", 0, "has tablet, mobile"},
		{"dashboard", "mobile", 400, "not both"},
		{"dashboard", "", 0, "greater than 0"},
	} {
		err := d.ShowScreen(c.screen, c.breakpoint, c.width)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ShowScreen(%q, %q, %g) = %v, want %q", c.screen, c.breakpoint, c.width, err, c.want)
		}
	}
}

func TestValidateResponsive(t *testing.T) {
	const layers = `"children":[{"type":"frame","id":"screen","width":800,"height":600,"children":[
		{"type":"frame","id":"inner","children":[{"type":"text","id":"title","content":"A"}]}]},
		{"type":"frame","id":"other","x":900,"width":100,"height":100}]`
	bp := func(id, sizes, overrides string) string {
		return `{"id":"` + id + `",` + sizes + `,"overrides":{` + overrides + `}}`
	}
	const tablet = `"maxWidth":700,"previewWidth":600,"previewHeight":900`
	const mobile = `"maxWidth":500,"previewWidth":390,"previewHeight":800`
	screen := func(id string, breakpoints ...string) string {
		return `"` + id + `":{"breakpoints":[` + strings.Join(breakpoints, ",") + `]}`
	}
	for _, c := range []struct{ name, responsive, want string }{
		{"valid", screen("screen", bp("t", tablet, `"screen":{"padding":8,"height":"fit_content"},"title":{"fontSize":12}`), bp("m", mobile, ``)), ""},
		{"unknown layer", screen("screen", bp("t", tablet, `"nope":{"gap":1}`)), `unknown layer "nope"`},
		{"layer of another screen", screen("screen", bp("t", tablet, `"other":{"gap":1}`)), `unknown layer "other"`},
		{"unknown property", screen("screen", bp("t", tablet, `"title":{"content":"B"}`)), `"content" cannot be overridden`},
		{"null", screen("screen", bp("t", tablet, `"title":{"fontSize":null}`)), "cannot be null"},
		{"screen's width", screen("screen", bp("t", tablet, `"screen":{"width":300}`)), `own "width"`},
		{"order of a grandchild", screen("screen", bp("t", tablet, `"screen":{"childOrder":["title"]}`)), "not a child"},
		{"nested frame", screen("inner", bp("t", tablet, ``)), "not a top-level frame"},
		{"missing screen", screen("gone", bp("t", tablet, ``)), "no such layer"},
		{"duplicate id", screen("screen", bp("t", tablet, ``), bp("t", mobile, ``)), `duplicate breakpoint "t"`},
		{"same maxWidth", screen("screen", bp("t", tablet, ``), bp("u", tablet, ``)), "same maxWidth"},
		{"preview too wide", screen("screen", bp("t", `"maxWidth":500,"previewWidth":600,"previewHeight":900`, ``)), "above its maxWidth"},
		{"preview in a narrower one", screen("screen", bp("t", `"maxWidth":700,"previewWidth":480,"previewHeight":900`, ``), bp("m", mobile, ``)), "narrower breakpoint"},
		{"no size", screen("screen", bp("t", `"maxWidth":700,"previewWidth":600`, ``)), "previewHeight must be greater than 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `{"version":"1",` + layers + `,"blueline":{"schemaVersion":1,"responsive":{` + c.responsive + `}}}`
			_, err := Parse(strings.NewReader(src), t.TempDir())
			switch {
			case c.want == "" && err != nil:
				t.Fatal(err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("Parse = %v, want %q", err, c.want)
			}
		})
	}
}

func TestOverridesLeaveWithTheirLayers(t *testing.T) {
	d := parseResponsive(t)
	w := NewWorkspace(d)
	saved, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Delete(d.Find("sidebar"), d.Find("second")); err != nil {
		t.Fatal(err)
	}
	mobile := d.Breakpoints("dashboard")[1]
	if _, ok := mobile.Overrides["sidebar"]; ok {
		t.Error("the removed sidebar kept its overrides")
	}
	if order := mobile.Overrides["stats"][ChildOrder].([]any); !slices.Equal(order, []any{"first"}) {
		t.Errorf("childOrder = %v, want the remaining child", order)
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	if got, _ := d.Bytes(); string(got) != string(saved) {
		t.Errorf("undo did not restore the overrides:\n%s", got)
	}
	if err := w.Delete(d.Find("dashboard")); err != nil {
		t.Fatal(err)
	}
	if d.Breakpoints("dashboard") != nil {
		t.Error("the removed screen kept its breakpoints")
	}
}

func TestRemovingAnOverrideRestoresInheritance(t *testing.T) {
	d := parseResponsive(t)
	w := NewWorkspace(d)
	if err := w.Edit("Clear", func(d *Document) error {
		return d.SetBreakpointOverride("content", "mobile", "padding", nil)
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.ShowScreen("dashboard", "mobile", 0); err != nil {
		t.Fatal(err)
	}
	if got := boxOf(t, d.Layout(nil), "stats").X; got != 24 {
		t.Errorf("stats x = %g, want the tablet's padding of 24", got)
	}
}

func TestRenamesReachBreakpointOverrides(t *testing.T) {
	d := parseResponsive(t)
	if err := d.RenameVariable("tight", "snug"); err != nil {
		t.Fatal(err)
	}
	if got := d.Breakpoints("dashboard")[1].Overrides["stats"]["gap"]; got != "$snug" {
		t.Errorf("gap = %v after renaming the variable, want $snug", got)
	}

	// Merging a design into one that uses the same ids renames the incoming
	// layers, and their breakpoints follow.
	dir := t.TempDir()
	into, err := Parse(strings.NewReader(responsiveDoc), dir)
	if err != nil {
		t.Fatal(err)
	}
	from, err := Parse(strings.NewReader(responsiveDoc), dir)
	if err != nil {
		t.Fatal(err)
	}
	renamed, _, err := into.MergeDesign(from)
	if err != nil {
		t.Fatal(err)
	}
	merged := into.Breakpoints(renamed["dashboard"])
	if len(merged) != 2 {
		t.Fatalf("merged screen has breakpoints %v", merged)
	}
	want := []any{renamed["second"], renamed["first"]}
	if got := merged[1].Overrides[renamed["stats"]][ChildOrder].([]any); !slices.Equal(got, want) {
		t.Errorf("childOrder = %v, want %v", got, want)
	}
}
