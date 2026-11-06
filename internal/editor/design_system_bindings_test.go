package editor

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"encoding/json"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"penpoc/internal/pen"
)

func saveBindingDocument(t *testing.T, d *pen.Document, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func bindingConsumer(t *testing.T) (*session, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "system", "romlin.lib.pen")
	saveBindingDocument(t, catalogueFixture(t), path)
	d := pen.NewDocument()
	d.SetDir(filepath.Join(filepath.Dir(path), "..", "designs"))
	if err := os.MkdirAll(d.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	s := newSession(d)
	if err := s.ws.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	d.AddChild(nil, &pen.Node{ID: "screen", Type: "frame", Props: map[string]any{"width": 300., "height": 160., "fill": "#FFFFFF", "stroke": map[string]any{"color": "#000000", "thickness": 3., "align": "inside", "enabled": true}}})
	d.AddChild(nil, &pen.Node{ID: "body", Type: "text", Props: map[string]any{"x": 20., "y": 190., "content": "A game worth playing", "fontSize": 14., "fill": "#FFFFFF"}})
	s.refresh()
	return s, path
}

func TestCanvasBindingInspectorAndAssetsActions(t *testing.T) {
	s, _ := bindingConsumer(t)
	a := &editorApp{sess: s}
	s.sel = []string{"screen"}
	tt := ui.NewTester(func(c *ui.Context) {
		applyAppearance(c)
		ui.Column(c).Fill().Padding(12).Gap(10).Children(func() {
			a.colorField(c, s.byPath["screen"], "fill", "Fill")
			a.colorField(c, s.byPath["screen"], "stroke", "Stroke")
			a.numField(c, s.byPath["screen"], "width", "Width", 0, 1000)
		})
	}, 420, 250)
	if err := tt.Click("Bind Fill"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if s.doc.FindLocal("screen").Str("fill") != "$romlin:color.action.primary" || !tt.HasText("#B5A8DC") {
		t.Fatal("binding did not display its live value")
	}
	if err := tt.Click("Unlink Fill"); err != nil {
		t.Fatal(err)
	}
	if s.doc.FindLocal("screen").Str("fill") != "#B5A8DC" {
		t.Fatal("unlink did not retain the resolved literal")
	}
	if err := tt.Click("Bind Stroke"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	stroke := (s.doc.FindLocal("screen")).Props["stroke"].(map[string]any)
	if stroke["color"] != "$romlin:color.action.primary" || stroke["align"] != "inside" || stroke["thickness"] != 3. {
		t.Fatalf("stroke settings were lost: %v", stroke)
	}
	if err := tt.Click("Bind Width"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("$romlin:space.md"); err != nil {
		t.Fatal(err)
	}
	if s.doc.FindLocal("screen").Str("width") != "$romlin:space.md" {
		t.Fatal("number token was not stored as a reference")
	}
	saveSystemUIArtifact(t, tt, "canvas-token-bindings.png")

	// Native Assets actions apply to the current selection, including mixed text.
	s.sel = []string{"body"}
	library := s.doc.Library("romlin").Clone()
	library.Variables = map[string]*pen.Variable{"color.action.primary": library.Variables["color.action.primary"], "palette.accent": library.Variables["palette.accent"]}
	assets := ui.NewTester(func(c *ui.Context) {
		applyAppearance(c)
		ui.Column(c).Fill().Padding(12).Gap(6).Children(func() { a.systemApplyAssets(c, "romlin", library) })
	}, 350, 600)
	if err := assets.Click("Apply fill color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if s.doc.FindLocal("body").Str("fill") != "$romlin:color.action.primary" {
		t.Fatal("Assets fill action wrote a literal")
	}
	if err := assets.Click("Apply text style body"); err != nil {
		t.Fatal(err)
	}
	if s.doc.FindLocal("body").Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("Assets typography action wrote a literal")
	}
	saveSystemUIArtifact(t, assets, "canvas-assets-apply.png")

	// The full editor shows the attached system and linked component artwork.
	s.doc.FindLocal("screen").Set("width", 300.)
	if err := s.bindProperty(s.byPath["screen"], "fill", "$romlin:color.surface.page"); err != nil {
		t.Fatal(err)
	}
	s.insertInstanceID("romlin:button-primary", P{360, 80})
	s.sel = []string{"screen"}
	a.sidebarTab = "Assets"
	full := ui.NewTester(a.view, 1440, 1000)
	saveSystemUIArtifact(t, full, "canvas-system-bound.png")
}

func TestCanvasTextStyleOneTransactionAndDescendantOverrides(t *testing.T) {
	s, _ := bindingConsumer(t)
	s.insertInstanceID("romlin:button-primary", P{400, 20})
	id := s.sel[0]
	label := id + "/button-label"
	s.sel = []string{"body", label, "screen"}
	before, _ := s.doc.Bytes()
	steps := s.ws.UndoDepth()
	if err := s.applyTextStyle("romlin", "body"); err != nil {
		t.Fatal(err)
	}
	if s.ws.UndoDepth() != steps+1 {
		t.Fatal("text style must be exactly one undo step")
	}
	s.refresh()
	for _, path := range []string{"body", label} {
		if got := s.byPath[path].Node.Str("fontWeight"); got != "$romlin:type.body.weight" {
			t.Fatalf("%s weight = %s", path, got)
		}
	}
	ref := s.doc.FindLocal(id)
	if (ref).Props["descendants"].(map[string]any)["button-label"].(map[string]any)["fontSize"] != "$romlin:type.body.size" {
		t.Fatal("instance style did not use descendant override")
	}
	if s.doc.FindLocal("screen").Has("fontSize") {
		t.Fatal("style affected nontext selection")
	}
	if !s.ws.Undo() {
		t.Fatal("undo failed")
	}
	if raw, _ := s.doc.Bytes(); !bytes.Equal(raw, before) {
		t.Fatal("style undo did not restore complete document")
	}
	if !s.ws.Redo() {
		t.Fatal("redo failed")
	}
}

func TestSystemRenameKeepsOldConsumersAndNestedBindings(t *testing.T) {
	s, path := bindingConsumer(t)
	library, err := pen.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	library.DesignSystem().Tokens["space.md"] = pen.TokenMetadata{DTCGType: "dimension", Unit: "px", Group: "Space"}
	library.Children[0].Set("padding", []any{"$space.md", 2.})
	library.Children[0].Set("descendants", map[string]any{"button-label": map[string]any{"type": "text", "id": "$space.md", "fill": map[string]any{"type": "color", "color": "$color.ink"}, "width": "$space.md", "content": "Use $space.md for gaps"}})
	library.DesignSystem().TextStyles["body"].Properties["letterSpacing"] = "$space.md"
	if err := library.RenameVariable("space.md", "space.medium"); err != nil {
		t.Fatal(err)
	}
	if library.Variables["space.md"].Value != "$space.medium" || library.DesignSystem().Tokens["space.md"].RenamedTo != "space.medium" || library.DesignSystem().Tokens["space.md"].Unit != "px" {
		t.Fatal("public alias lost its target or semantic metadata")
	}
	desc := (library.Children[0]).Props["descendants"].(map[string]any)["button-label"].(map[string]any)
	if desc["id"] != "$space.md" || desc["content"] != "Use $space.md for gaps" || desc["width"] != "$space.medium" {
		t.Fatalf("rename did not distinguish exact bindings/identifiers/prose: %v", desc)
	}
	if library.DesignSystem().TextStyles["body"].Properties["letterSpacing"] != "$space.medium" {
		t.Fatal("recipe did not move")
	}
	s.doc.FindLocal("screen").Set("width", "$romlin:space.md")
	consumerPath := filepath.Join(s.doc.Dir(), "old.pen")
	saveBindingDocument(t, s.doc, consumerPath)
	saveBindingDocument(t, library, path)
	f, err := os.Open(consumerPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reopened, err := pen.Parse(f, filepath.Dir(consumerPath))
	if err != nil {
		t.Fatal(err)
	}
	if width, ok := reopened.EvalNum(reopened.FindLocal("screen"), "width", nil); !ok || width != 16 {
		t.Fatalf("old consumer alias = %v/%v", width, ok)
	}
	for _, ref := range tokenReferences(reopened, "number") {
		if ref == "$romlin:space.md" {
			t.Fatal("retired alias offered for new bindings")
		}
	}
}

func TestClipboardImportedInstanceCollisionsAndPortableReopen(t *testing.T) {
	s, _ := bindingConsumer(t)
	s.insertInstanceID("romlin:button-primary", P{20, 20})
	id := s.sel[0]
	if s.docNode(s.byPath[id]) == nil || s.docNode(s.byPath[id+"/button-label"]) != nil {
		t.Fatal("document instance boundary is wrong")
	}
	raw, count, err := s.clipboardString()
	if err != nil || count != 1 {
		t.Fatalf("direct instance copy: %d, %v", count, err)
	}
	var payload clipPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Imports) != 1 || len(payload.Defs) != 0 {
		t.Fatal("imported instance was flattened or omitted its import")
	}
	s.doc.FindLocal(id).SetNodeTheme("mode", "Cabinet")
	explicit, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	var explicitPayload clipPayload
	if err := json.Unmarshal([]byte(explicit), &explicitPayload); err != nil {
		t.Fatal(err)
	}
	explicitNode, err := pen.ParseNode(explicitPayload.Nodes[0])
	if err != nil || explicitNode.NodeTheme()["mode"] != "Cabinet" {
		t.Fatal("copy discarded explicit source node theme")
	}

	destination := filepath.Join(t.TempDir(), "designs")
	if err := os.MkdirAll(destination, 0700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(destination, "other.lib.pen")
	saveBindingDocument(t, pen.NewDesignSystem("Other"), other)
	d := pen.NewDocument()
	d.SetDir(destination)
	d.Themes = map[string][]string{"mode": {"Console", "Cabinet"}}
	d.Imports = map[string]string{"romlin": "other.lib.pen"}
	if err := d.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	dst := newSession(d)
	dst.refresh()
	before, _ := d.Bytes()
	dst.pasteRaw(raw, false)
	if len(d.Children) != 1 || d.Children[0].RefID() != "romlin-2:button-primary" {
		t.Fatalf("paste lost qualified linkage: %v, %s", d.Children, dst.status)
	}
	if got := d.Children[0].NodeTheme()["mode"]; got != "" {
		t.Fatalf("paste pinned an implicit source mode: %s", got)
	}
	if filepath.IsAbs(d.Imports["romlin-2"]) {
		t.Fatal("paste saved absolute import path")
	}
	if !dst.ws.Undo() {
		t.Fatal("undo paste")
	}
	if after, _ := d.Bytes(); !bytes.Equal(before, after) {
		t.Fatalf("paste undo did not restore imports/artwork: before %s, after %s", before, after)
	}
	if !dst.ws.Redo() {
		t.Fatal("redo paste")
	}
	path := filepath.Join(destination, "pasted.pen")
	saveBindingDocument(t, d, path)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reopened, err := pen.Parse(f, destination)
	if err != nil {
		t.Fatal(err)
	}
	session := newSession(reopened)
	session.refresh()
	if fill := session.roots[0].Node.Str("fill"); fill != "$romlin-2:color.action.primary" {
		t.Fatalf("reopened fill lost library scope: %s", fill)
	}
	if color, err := reopened.Eval(session.roots[0].Node.Str("fill"), nil); err != nil || color != "#B5A8DC" {
		t.Fatalf("reopened binding: %v, %v", color, err)
	}
}

func TestClipboardTransitiveVariablesThemesAndAtomicReplacement(t *testing.T) {
	d := pen.NewDocument()
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}, "unrelated": {"Default", "Alternative"}}
	d.Variables = map[string]*pen.Variable{"base": {Type: "color", Value: []any{map[string]any{"value": "#FFFFFF", "theme": map[string]any{"mode": "Light"}}, map[string]any{"value": "#000000", "theme": map[string]any{"mode": "Dark"}}}}, "alias": {Type: "color", Value: "$base"}, "semantic": {Type: "color", Value: "$alias"}}
	d.AddChild(nil, &pen.Node{ID: "paint", Type: "rectangle", Props: map[string]any{"width": 40., "height": 40., "fill": []any{map[string]any{"type": "color", "color": "$semantic"}}}})
	s := newSession(d)
	s.refresh()
	s.sel = []string{"paint"}
	raw, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	var payload clipPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Themes) != 1 || payload.Themes["unrelated"] != nil {
		t.Fatal("clipboard carried unrelated source theme axes")
	}
	dst := pen.NewDocument()
	dst.SetDir(t.TempDir())
	dst.Themes = map[string][]string{"mode": {"Dark", "Light"}}
	dst.Variables = map[string]*pen.Variable{"base": {Type: "color", Value: "#FF0000"}, "alias": {Type: "color", Value: "$base"}, "semantic": {Type: "color", Value: "$alias"}}
	s2 := newSession(dst)
	s2.refresh()
	s2.pasteRaw(raw, false)
	if len(dst.Children) != 1 || len(dst.Variables) != 6 {
		t.Fatalf("alias closure not carried/remapped: %v, %s", dst.Variables, s2.status)
	}
	if !reflect.DeepEqual(dst.Themes["mode"], []string{"Dark", "Light"}) {
		t.Fatal("paste changed destination default mode")
	}
	color, err := dst.Eval(pen.PaintColor((dst.Children[0]).Props["fill"]), dst.NodeTheme(dst.Children[0]))
	if err != nil || color != "#000000" {
		t.Fatalf("copied aliases did not follow destination mode: %v,%v", color, err)
	}
	before, _ := dst.Bytes()
	steps := s2.ws.UndoDepth()
	invalid := clipPayload{Type: clipType, Nodes: []json.RawMessage{json.RawMessage(`{"id":"replacement","type":"ref","ref":"missing:button"}`)}, Imports: map[string]string{"missing": filepath.Join(t.TempDir(), "missing.pen")}}
	bad, _ := json.Marshal(invalid)
	s2.pasteRaw(string(bad), true)
	if after, _ := dst.Bytes(); !bytes.Equal(before, after) || s2.ws.UndoDepth() != steps {
		t.Fatal("failed replacement destroyed selected artwork/history")
	}
}

func TestInstanceDetachDeleteAndPortableAssets(t *testing.T) {
	s, path := bindingConsumer(t)
	lib, err := pen.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	lib.Children[0].Set("fill", map[string]any{"type": "image", "url": "art.png"})
	saveBindingDocument(t, lib, path)
	if err := s.doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	s.insertInstanceID("romlin:button-primary", P{20, 20})
	id := s.sel[0]
	a := &editorApp{sess: s}
	tt := ui.NewTester(func(c *ui.Context) {
		applyAppearance(c)
		ui.Column(c).Fill().Padding(12).Gap(6).Children(func() { a.nodeInspector(c, s.byPath[id]) })
	}, 330, 1200)
	if err := tt.Click("Detach instance"); err != nil {
		t.Fatal(err)
	}
	detached := s.doc.FindLocal(id)
	if detached == nil || detached.Type == "ref" {
		t.Fatal("selected instance did not detach")
	}
	uri := (detached).Props["fill"].(map[string]any)["url"].(string)
	if filepath.IsAbs(uri) || canonicalDocumentPath(filepath.Join(s.doc.Dir(), uri)) != canonicalDocumentPath(filepath.Join(filepath.Dir(path), "art.png")) {
		t.Fatalf("detached asset is not portable: %s", uri)
	}
	if detached.Children[0].Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("detach discarded qualified token bindings")
	}
	if !s.ws.Undo() {
		t.Fatal("undo detach")
	}
	s.refresh()
	s.sel = []string{id}
	s.deleteSelection()
	if s.doc.FindLocal(id) != nil {
		t.Fatal("direct instance could not be deleted")
	}
	if !s.ws.Undo() {
		t.Fatal("undo instance delete")
	}
}

func TestSystemSaveRefreshAndExternalReloadPreserveConsumerHistory(t *testing.T) {
	s, path := bindingConsumer(t)
	lib, err := pen.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	source := newSession(lib)
	source.systemSavedPath = canonicalDocumentPath(path)
	source.systemSavedBytes, _ = os.ReadFile(path)
	oldHost := appTools
	appTools = &toolHost{sessions: map[string]*session{path: source, "consumer": s}}
	t.Cleanup(func() { appTools = oldHost })
	invalidations := 0
	s.invalidateFn = func() { invalidations++ }
	s.sel = []string{"screen"}
	if err := s.bindProperty(s.byPath["screen"], "fill", "$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	s.refresh()
	if err := s.ws.EditSimple("Literal override", func(d *pen.Document) { d.FindLocal("body").Set("fill", "#112233") }); err != nil {
		t.Fatal(err)
	}
	before, _ := s.doc.Bytes()
	steps := s.ws.UndoDepth()
	s.doc.ThemeOverride = pen.Theme{"mode": "Console"}
	if err := source.ws.EditSimple("Library color", func(d *pen.Document) { d.Variables["palette.accent"].Value = "#123456" }); err != nil {
		t.Fatal(err)
	}
	source.refreshSavedSystem(path, false, false)
	if invalidations != 0 {
		t.Fatal("unsaved system edits refreshed consumers")
	}
	saveBindingDocument(t, lib, path)
	source.refreshSavedSystem(path, false, false)
	if invalidations != 1 {
		t.Fatal("completed save did not repaint consumer")
	}
	if color, err := s.doc.Eval("$romlin:color.action.primary", nil); err != nil || color != "#123456" {
		t.Fatalf("save did not refresh binding: %v,%v", color, err)
	}
	if after, _ := s.doc.Bytes(); !bytes.Equal(before, after) || s.ws.UndoDepth() != steps || s.doc.FindLocal("body").Str("fill") != "#112233" {
		t.Fatal("refresh overwrote consumer edits/history")
	}
	if !s.ws.Undo() {
		t.Fatal("undo consumer")
	}
	if color, _ := s.doc.Eval("$romlin:color.action.primary", nil); color != "#123456" {
		t.Fatal("canvas undo undid saved library")
	}
	if s.doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("canvas undo reset active mode")
	}
	if !source.ws.Undo() {
		t.Fatal("library undo failed")
	}
	saveBindingDocument(t, lib, path)
	source.refreshSavedSystem(path, false, false)
	if color, _ := s.doc.Eval("$romlin:color.action.primary", nil); color != "#B5A8DC" {
		t.Fatal("library undo followed by save did not refresh consumer")
	}

	current, _ := s.doc.Bytes()
	currentSteps := s.ws.UndoDepth()
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.reloadLibraries(); err == nil || !strings.Contains(s.libraryError, "last loaded") || s.status != s.libraryError {
		t.Fatal("failed reload did not label retained cache")
	}
	if after, _ := s.doc.Bytes(); !bytes.Equal(current, after) || s.ws.UndoDepth() != currentSteps {
		t.Fatal("failed external reload mutated consumer")
	}
	lib.Variables["palette.accent"].Value = "#654321"
	saveBindingDocument(t, lib, path)
	if err := s.reloadLibraries(); err != nil || s.libraryError != "" {
		t.Fatalf("external reload: %v, %s", err, s.libraryError)
	}
	if color, _ := s.doc.Eval("$romlin:color.action.primary", nil); color != "#654321" {
		t.Fatal("external reload did not update bound value")
	}
}
