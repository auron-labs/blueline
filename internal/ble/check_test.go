package ble

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func addNode(d *Document, parent *Node, typ string, props map[string]any) *Node {
	n := &Node{Type: typ, ID: d.NewID(typ), props: props}
	d.AddChild(parent, n)
	return n
}

// checkBindings is what a BindingCheck reports in every top-level layer.
func checkBindings(d *Document) []Finding {
	check := d.NewBindingCheck()
	findings := make([]Finding, 0, len(d.Children))
	for _, root := range d.Children {
		findings = append(findings, check.Layer(root)...)
	}
	return findings
}

func findingsFor(findings []Finding, nodeID string) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.NodeID == nodeID {
			out = append(out, f)
		}
	}
	return out
}

func TestCheckBindingsBoundDocumentIsClean(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	if got := checkBindings(d); len(got) != 0 {
		t.Fatalf("a bound design reported %+v", got)
	}
}

func TestCheckBindingsLiteralsMatchTokensInTheCurrentMode(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	cabinet := addNode(d, nil, "rectangle", map[string]any{"fill": "#F4F0FAFF"}) // ink in Cabinet, opaque alpha
	stroked := addNode(d, nil, "rectangle", map[string]any{"stroke": "#1f1c24", "strokeWidth": 2.})
	translucent := addNode(d, nil, "rectangle", map[string]any{"fill": "#f4f0fa80"})
	console := addNode(d, nil, "frame", map[string]any{"theme": map[string]any{"mode": "Console"}})
	inConsole := addNode(d, console, "rectangle", map[string]any{"fill": "#f4f0fa"}) // Cabinet value, wrong mode here

	findings := checkBindings(d)
	want := []Finding{{NodeID: cabinet.ID, Property: "fill", Kind: FindingLiteral, Value: "#F4F0FAFF", SuggestedTokens: []string{"$romlin:color.ink"}}}
	if got := findingsFor(findings, cabinet.ID); !reflect.DeepEqual(got, want) {
		t.Errorf("opaque alpha: got %+v want %+v", got, want)
	}
	if got := findingsFor(findings, stroked.ID); len(got) != 1 || got[0].Property != "stroke" || got[0].SuggestedTokens[0] != "$romlin:color.surface.page" {
		t.Errorf("stroke: got %+v", got)
	}
	if got := findingsFor(findings, translucent.ID); len(got) != 0 {
		t.Errorf("a translucent colour is not the token: %+v", got)
	}
	if got := findingsFor(findings, inConsole.ID); len(got) != 0 {
		t.Errorf("flagged a value that differs in the node's mode: %+v", got)
	}

	d.ThemeOverride = Theme{"mode": "Console"}
	if got := findingsFor(checkBindings(d), cabinet.ID); len(got) != 0 {
		t.Errorf("Console mode still matched the Cabinet value: %+v", got)
	}
	if got := findingsFor(checkBindings(d), inConsole.ID); len(got) != 0 {
		t.Errorf("Console frame: %+v", got)
	}
}

func TestCheckBindingsTypeAndSpacing(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	text := addNode(d, nil, "text", map[string]any{"content": "Hi", "fontFamily": "Inter", "fontSize": 14., "fontWeight": 400., "letterSpacing": 0.})
	other := addNode(d, nil, "frame", map[string]any{"gap": 16., "cornerRadius": 8., "padding": []any{16., 24.}})
	near := addNode(d, nil, "frame", map[string]any{"gap": 14., "padding": 0.})      // no spacing token is 14, 0 is the default
	body := addNode(d, nil, "text", map[string]any{"content": "x", "fontSize": 16.}) // spacing token, not a size token

	findings := checkBindings(d)
	got := map[string]string{}
	for _, f := range findingsFor(findings, text.ID) {
		got[f.Property] = f.SuggestedTokens[0]
	}
	wantText := map[string]string{"fontFamily": "$romlin:type.body.family", "fontSize": "$romlin:type.body.size", "fontWeight": "$romlin:type.body.weight"}
	if !reflect.DeepEqual(got, wantText) {
		t.Errorf("text: got %v want %v", got, wantText)
	}
	got = map[string]string{}
	for _, f := range findingsFor(findings, other.ID) {
		got[f.Property] = f.SuggestedTokens[0]
	}
	wantFrame := map[string]string{"gap": "$romlin:space.md", "cornerRadius": "$romlin:radius.md", "padding[0]": "$romlin:space.md"}
	if !reflect.DeepEqual(got, wantFrame) {
		t.Errorf("frame: got %v want %v", got, wantFrame)
	}
	if f := findingsFor(findings, near.ID); len(f) != 0 {
		t.Errorf("near.ID: %+v", f)
	}
	if f := findingsFor(findings, body.ID); len(f) != 0 {
		t.Errorf("font size matched a spacing token: %+v", f)
	}
}

func TestCheckBindingsUnresolvedInTheShownMode(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	d.Themes["mode"] = []string{"Dark", "Light"} // modes the system does not have
	ink := addNode(d, nil, "rectangle", map[string]any{"fill": "$romlin:color.ink"})
	console := addNode(d, nil, "frame", map[string]any{"theme": map[string]any{"mode": "Console"}})
	inConsole := addNode(d, console, "rectangle", map[string]any{"fill": "$romlin:color.ink"})

	findings := checkBindings(d)
	got := findingsFor(findings, ink.ID)
	if len(got) != 1 || got[0].Kind != FindingUnresolvedToken || got[0].Value != "$romlin:color.ink" || !strings.Contains(got[0].Problem, "mode Dark") {
		t.Errorf("ink: %+v", got)
	}
	if got := findingsFor(findings, inConsole.ID); len(got) != 0 {
		t.Errorf("a mode the system has reported %+v", got)
	}
}

func TestCheckBindingsNeedsAnAttachedSystem(t *testing.T) {
	d := NewDocument()
	addNode(d, nil, "rectangle", map[string]any{"fill": "#ffffff"})
	if got := checkBindings(d); len(got) != 0 {
		t.Fatalf("no system, got %+v", got)
	}
}

func TestCheckBindingsMissingTokens(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	gone := addNode(d, nil, "rectangle", map[string]any{"fill": "$romlin:color.gone"})
	unqualified := addNode(d, nil, "rectangle", map[string]any{"fill": "$color.ink"})
	nested := addNode(d, nil, "rectangle", map[string]any{"stroke": "$stroke.missing", "strokeWidth": 1.})

	findings := checkBindings(d)
	if got := findingsFor(findings, gone.ID); len(got) != 1 || got[0].Kind != FindingMissingToken || got[0].Value != "$romlin:color.gone" || len(got[0].SuggestedTokens) != 0 {
		t.Errorf("gone: %+v", got)
	}
	if got := findingsFor(findings, unqualified.ID); len(got) != 1 || got[0].Kind != FindingMissingToken || !reflect.DeepEqual(got[0].SuggestedTokens, []string{"$romlin:color.ink"}) {
		t.Errorf("unqualified: %+v", got)
	}
	if got := findingsFor(findings, nested.ID); len(got) != 1 || got[0].Property != "stroke" || got[0].Value != "$stroke.missing" {
		t.Errorf("nested: %+v", got)
	}
}

func TestCheckBindingsLayerNamesAreNotTokens(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	named := addNode(d, nil, "text", map[string]any{"name": "$0.0000", "content": "$0.0000"})
	if got := findingsFor(checkBindings(d), named.ID); len(got) != 0 {
		t.Fatalf("a layer name was read as a token: %+v", got)
	}
}

func TestCheckBindingsDetachedInstances(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	ws := NewWorkspace(d)
	if err := ws.Detach(d.Find("play-card")); err != nil {
		t.Fatal(err)
	}
	got := findingsFor(checkBindings(d), "play-card")
	if len(got) != 1 || got[0].Kind != FindingDetachedInstance || got[0].Component != "romlin:game-card" {
		t.Fatalf("detached card: %+v", got)
	}
	for _, f := range checkBindings(d) {
		if f.NodeID == "custom-card" {
			t.Errorf("a linked instance was flagged: %+v", f)
		}
	}

	// Edited text and a new position keep the match; restyling does not.
	card := d.Find("play-card")
	card.Set("x", 900.)
	card.Children()[0].Set("content", "Another game")
	if got := findingsFor(checkBindings(d), "play-card"); len(got) != 1 {
		t.Fatalf("edited copy: %+v", got)
	}
	card.Children()[0].Set("fontSize", 40.)
	for _, f := range findingsFor(checkBindings(d), "play-card") {
		if f.Kind == FindingDetachedInstance {
			t.Fatalf("a restyled copy is no longer the component: %+v", f)
		}
	}
}

func TestBindTokenIsOneUndoableStep(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	ws := NewWorkspace(d)
	n := addNode(d, nil, "frame", map[string]any{"fill": "#F4F0FA", "stroke": "#1f1c24", "strokeWidth": 2., "padding": []any{16., 24.}})
	before := ws.UndoDepth()

	if err := ws.BindToken(n.ID, "fill", "$romlin:color.ink"); err != nil {
		t.Fatal(err)
	}
	if err := ws.BindToken(n.ID, "stroke", "$romlin:color.surface.page"); err != nil {
		t.Fatal(err)
	}
	if err := ws.BindToken(n.ID, "padding[0]", "$romlin:space.md"); err != nil {
		t.Fatal(err)
	}
	if got := ws.UndoDepth() - before; got != 3 {
		t.Fatalf("each fix is one undo step, got %d steps for 3 fixes", got)
	}
	n = d.Find(n.ID)
	if n.Value("fill") != "$romlin:color.ink" {
		t.Errorf("fill = %v", n.Value("fill"))
	}
	if n.Value("stroke") != "$romlin:color.surface.page" || n.Value("strokeWidth") != 2. {
		t.Errorf("stroke = %v, width = %v", n.Value("stroke"), n.Value("strokeWidth"))
	}
	if padding := n.Value("padding").([]any); padding[0] != "$romlin:space.md" || padding[1] != 24. {
		t.Errorf("padding = %v", padding)
	}
	if got := findingsFor(checkBindings(d), n.ID); len(got) != 0 {
		t.Errorf("bound values still reported: %+v", got)
	}
	ws.Undo()
	if padding := d.Find(n.ID).Value("padding").([]any); padding[0] == "$romlin:space.md" {
		t.Errorf("undo left padding = %v", padding)
	}

	if err := ws.BindToken(n.ID, "gap", "$romlin:color.ink"); err == nil {
		t.Error("bound a colour token to a number property")
	}
	if err := ws.BindToken(n.ID, "width", "$romlin:space.md"); err == nil {
		t.Error("bound an unsupported property")
	}
	if err := ws.BindToken("missing", "fill", "$romlin:color.ink"); err == nil {
		t.Error("bound a missing node")
	}
}

func TestBindLiteralsBindsOnlyAcceptedNodes(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	ws := NewWorkspace(d)
	var in, out *Node
	err := ws.Edit("Add", func(d *Document) error {
		in = addNode(d, nil, "rectangle", map[string]any{"fill": "#F4F0FA", "cornerRadius": 8.})
		out = addNode(d, nil, "rectangle", map[string]any{"fill": "#F4F0FA"})
		if got := d.BindLiterals(func(f Finding) bool { return f.NodeID == in.ID }); got != 2 {
			t.Errorf("bound %d, want 2", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if in.Value("fill") != "$romlin:color.ink" || in.Value("cornerRadius") != "$romlin:radius.md" {
		t.Errorf("accepted node = %v", in.props)
	}
	if out.Value("fill") != "#F4F0FA" {
		t.Errorf("other node = %v", out.props)
	}
}

// systemDocument is a design system that is also the document being checked.
func systemDocument(tokens map[string]struct {
	typ, group string
	value      any
},
) *Document {
	d := NewDesignSystem("Test")
	d.Variables = map[string]*Variable{}
	for name, token := range tokens {
		d.Variables[name] = &Variable{Type: token.typ, Value: token.value}
		d.setTokenMetadata(name, &token.group, nil)
	}
	return d
}

func TestCheckBindingsSuggestsOnlyTokensOfTheRightKind(t *testing.T) {
	type tok = struct {
		typ, group string
		value      any
	}
	d := systemDocument(map[string]tok{
		"radius.sm":       {"number", "Radius", 6.},
		"radius.md":       {"number", "Radius", 10.},
		"space.sm":        {"number", "Spacing", 8.},
		"accent.onAccent": {"color", "Accent", "#ffffff"},
		"surface.card":    {"color", "Surface", "#FFFFFF"},
		"text.onDark":     {"color", "Text", "#ffffff"},
	})
	gap := addNode(d, nil, "frame", map[string]any{"gap": 6., "padding": 10., "fill": "#ffffff"})
	rounded := addNode(d, nil, "frame", map[string]any{"cornerRadius": 6., "padding": 8.})
	label := addNode(d, nil, "text", map[string]any{"content": "x", "fill": "#ffffff"})

	findings := checkBindings(d)
	if got := findingsFor(findings, gap.ID); len(got) != 1 || got[0].Property != "fill" || !reflect.DeepEqual(got[0].SuggestedTokens, []string{"$surface.card"}) {
		t.Errorf("a gap or padding matched a radius token, or a fill an on-colour: %+v", got)
	}
	want := map[string]string{"cornerRadius": "$radius.sm", "padding": "$space.sm"}
	got := map[string]string{}
	for _, f := range findingsFor(findings, rounded.ID) {
		got[f.Property] = f.SuggestedTokens[0]
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("true positives: got %v want %v", got, want)
	}
	if got := findingsFor(findings, label.ID); len(got) != 1 || !slices.Contains(got[0].SuggestedTokens, "$accent.onAccent") {
		t.Errorf("text may bind an on-colour: %+v", got)
	}
}

func TestCheckBindingsUngroupedNumbersStillMatchByValue(t *testing.T) {
	d := systemDocument(map[string]struct {
		typ, group string
		value      any
	}{"size.a": {"number", "", 12.}})
	n := addNode(d, nil, "frame", map[string]any{"gap": 12.})
	if got := findingsFor(checkBindings(d), n.ID); len(got) != 1 {
		t.Errorf("no role words anywhere should fall back to value: %+v", got)
	}
}

func TestOverlapFindings(t *testing.T) {
	frame := func(d *Document, name string, x, y float64) *Node {
		return addNode(d, nil, "frame", map[string]any{"name": name, "x": x, "y": y, "width": 100., "height": 100.})
	}
	d := &Document{}
	a := frame(d, "A", 0, 0)
	b := frame(d, "B", 50, 60)
	frame(d, "Touching", 0, -100)
	frame(d, "Far", 500, 500)

	got := d.Layout(nil).OverlapFindings()
	if len(got) != 1 || got[0].NodeID != a.ID || got[0].Kind != FindingOverlap {
		t.Fatalf("want one overlap on A, got %+v", got)
	}
	for _, want := range []string{`"A" (` + a.ID, `"B" (` + b.ID, "x=50 y=60 width=50 height=40"} {
		if !strings.Contains(got[0].Problem, want) {
			t.Errorf("message %q lacks %q", got[0].Problem, want)
		}
	}
}

func TestOverflowFindings(t *testing.T) {
	d := &Document{}
	page := addNode(d, nil, "frame", map[string]any{"name": "Page", "layout": "none", "width": 200., "height": 100.})
	sidebar := addNode(d, page, "frame", map[string]any{"name": "Sidebar", "layout": "vertical", "width": 60., "height": "fill_container"})
	addNode(d, sidebar, "frame", map[string]any{"width": 60., "height": 80.})
	last := addNode(d, sidebar, "frame", map[string]any{"width": 60., "height": 40.})
	clipped := addNode(d, nil, "frame", map[string]any{"layout": "none", "x": 400., "width": 50., "height": 50., "clip": true})
	addNode(d, clipped, "frame", map[string]any{"x": 20., "width": 100., "height": 10.})

	laid := d.Layout(nil)
	got := make([]Finding, 0, len(laid.Roots))
	for _, root := range laid.Roots {
		got = append(got, laid.RootOverflowFindings(root)...)
	}
	if len(got) != 1 || got[0].Kind != FindingOverflow {
		t.Fatalf("want one overflow, got %+v", got)
	}
	if got[0].NodeID != sidebar.ID {
		t.Errorf("want the finding on the sidebar, got %q", got[0].NodeID)
	}
	if want := []EdgeOverflow{{Edge: "bottom", By: 20}}; !reflect.DeepEqual(got[0].Past, want) {
		t.Errorf("edges passed = %+v, want %+v", got[0].Past, want)
	}
	for _, want := range []string{`"Sidebar" (` + sidebar.ID + `)`, "bottom by 20", last.ID} {
		if !strings.Contains(got[0].Problem, want) {
			t.Errorf("message %q lacks %q", got[0].Problem, want)
		}
	}
}

func TestConnectTokensIsOneUndoStepScopedByIDs(t *testing.T) {
	type tok = struct {
		typ, group string
		value      any
	}
	d := systemDocument(map[string]tok{
		"accent.onAccent": {"color", "Accent", "#ffffff"},
		"surface.card":    {"color", "Surface", "#FFFFFF"},
		"space.sm":        {"number", "Spacing", 8.},
	})
	ws := NewWorkspace(d)
	label := addNode(d, nil, "text", map[string]any{"content": "x", "fill": "#ffffff"})
	box := addNode(d, nil, "frame", map[string]any{"gap": 8., "fill": "#ffffff"})
	other := addNode(d, nil, "frame", map[string]any{"gap": 8.})
	first := findingsFor(checkBindings(d), label.ID)[0].SuggestedTokens
	if len(first) < 2 {
		t.Fatalf("want an ambiguous finding, got %v", first)
	}

	depth := ws.UndoDepth()
	n, err := ws.ConnectTokens(label.ID, box.ID)
	if err != nil || n != 3 {
		t.Fatalf("bound %d, %v", n, err)
	}
	if ws.UndoDepth()-depth != 1 {
		t.Errorf("want one undo step, got %d", ws.UndoDepth()-depth)
	}
	if label.Value("fill") != first[0] {
		t.Errorf("ambiguous fill = %v, want first suggestion %s", label.Value("fill"), first[0])
	}
	if other.Value("gap") != 8. {
		t.Errorf("node outside the scope changed: %v", other.Value("gap"))
	}

	if n, _ := ws.ConnectTokens(); n != 1 || other.Value("gap") != "$space.sm" {
		t.Errorf("unscoped bound %d, gap = %v", n, other.Value("gap"))
	}
	if n, _ := ws.ConnectTokens(); n != 0 {
		t.Errorf("nothing left to bind, got %d", n)
	}
	ws.Undo()
	if got, _ := Number(ws.Doc.Find(other.ID).Value("gap")); got != 8 {
		t.Errorf("undo did not restore the last connect: %v", got)
	}
}

func TestChooseTokenReplacesOnlyTheMissingTokenInOneStep(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1",
		"variables":{"kept":{"type":"color","value":"#111111"},"next":{"type":"color","value":"#222222"}},
		"children":[{"id":"box","type":"rectangle","width":10,"height":10,"fill":["$kept",{"type":"color","color":"$gone"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	if err := w.ChooseToken("box", "fill", "$gone", "$next"); err != nil {
		t.Fatal(err)
	}
	fill := w.Doc.Find("box").Value("fill").([]any)
	if fill[0] != "$kept" || fill[1].(map[string]any)["color"] != "$next" || w.UndoDepth() != 1 {
		t.Errorf("fill = %v after %d steps", fill, w.UndoDepth())
	}
}

// Text styles can share a family, and binding takes the first suggestion.
func TestCheckBindingsSuggestsTextStyleTokensInOneOrder(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1",
		"variables":{"a.family":{"type":"string","value":"Inter"},"b.family":{"type":"string","value":"Inter"}},
		"blueline":{"schemaVersion":1,"designSystem":{"title":"Kit","textStyles":{
			"b":{"properties":{"fontFamily":"$b.family"}},"a":{"properties":{"fontFamily":"$a.family"}}}}},
		"children":[{"id":"text","type":"text","content":"Hi","fontFamily":"Inter"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		got := checkBindings(d)
		if len(got) != 1 || !slices.Equal(got[0].SuggestedTokens, []string{"$a.family", "$b.family"}) {
			t.Fatalf("findings = %+v", got)
		}
	}
}
