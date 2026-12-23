package editor

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/session"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func saveBindingDocument(t *testing.T, d *ble.Document, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func bindingConsumer(t *testing.T) (*canvas, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "system", "romlin.lib.ble")
	saveBindingDocument(t, catalogueFixture(t), path)
	d := ble.NewDocument()
	d.SetDir(filepath.Join(filepath.Dir(path), "..", "designs"))
	if err := os.MkdirAll(d.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	if err := s.WS.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	d.AddChild(nil, ble.NewNode("screen", "frame", map[string]any{"width": 300., "height": 160., "fill": "#FFFFFF", "stroke": map[string]any{"type": "color", "color": "#000000", "enabled": true}, "strokeWidth": 3., "strokeAlignment": "inner"}))
	d.AddChild(nil, ble.NewNode("body", "text", map[string]any{"x": 20., "y": 190., "content": "A game worth playing", "fontSize": 14., "fill": "#FFFFFF"}))
	s.InvalidateLayout()
	return s, path
}

func TestCanvasBindingInspectorAndAssetsActions(t *testing.T) {
	s, _ := bindingConsumer(t)
	a := &editorApp{cv: s}
	s.Sel = []string{"screen"}
	tt := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
			a.colorField(s.FindPath("screen"), "fill", "Fill")
			a.colorField(s.FindPath("screen"), "stroke", "Stroke")
			a.numField(s.FindPath("screen"), "width", "Width", 0, 1000)
		})
	}, 420, 250)
	if err := tt.Click("Bind Fill"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if s.Doc.FindLocal("screen").Str("fill") != "$romlin:color.action.primary" || !tt.HasText("color.action.primary") {
		t.Fatal("binding did not show its token")
	}
	chooseMenuItem(t, tt, "Bound Fill to $romlin:color.action.primary", "Detach")
	if s.Doc.FindLocal("screen").Str("fill") != "#B5A8DC" {
		t.Fatal("unlink did not retain the resolved literal")
	}
	if err := tt.Click("Bind Stroke"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	stroke := s.Doc.FindLocal("screen").Value("stroke").(map[string]any)
	if stroke["color"] != "$romlin:color.action.primary" || stroke["enabled"] != true {
		t.Fatalf("stroke settings were lost: %v", stroke)
	}
	if err := tt.Click("Bind Width"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$romlin:space.md"); err != nil {
		t.Fatal(err)
	}
	if s.Doc.FindLocal("screen").Str("width") != "$romlin:space.md" {
		t.Fatal("number token was not stored as a reference")
	}
	saveSystemUIArtifact(t, tt, "canvas-token-bindings.png")

	// Native Assets actions apply to the current selection, including mixed text.
	s.Sel = []string{"body"}
	library := s.Doc.Library("romlin").Clone()
	library.Variables = map[string]*ble.Variable{"color.action.primary": library.Variables["color.action.primary"], "palette.accent": library.Variables["palette.accent"]}
	assets := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(6)).Children(func() { a.systemApplyAssets("romlin", library, a.newAssetsModel()) })
	}, 350, 600)
	if err := assets.Click("Action"); err != nil {
		t.Fatal(err)
	}
	if err := assets.Click("Apply fill color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if s.Doc.FindLocal("body").Str("fill") != "$romlin:color.action.primary" {
		t.Fatal("Assets fill action wrote a literal")
	}
	if err := assets.RightClick("Apply fill color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if err := assets.ChooseMenuItem("Apply as stroke"); err != nil {
		t.Fatal(err)
	}
	if ble.PaintColor(s.Doc.FindLocal("body").Value("stroke")) != "$romlin:color.action.primary" {
		t.Fatalf("Assets stroke action did not bind the token: %v", s.Doc.FindLocal("body").Value("stroke"))
	}
	if err := assets.Click("Text styles"); err != nil {
		t.Fatal(err)
	}
	if err := assets.Click("Apply text style body"); err != nil {
		t.Fatal(err)
	}
	if s.Doc.FindLocal("body").Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("Assets typography action wrote a literal")
	}
	saveSystemUIArtifact(t, assets, "canvas-assets-apply.png")

	// The full editor shows the attached system and linked component artwork.
	s.Doc.FindLocal("screen").Set("width", 300.)
	if err := s.bindProperty(s.FindPath("screen"), "fill", "$romlin:color.surface.page"); err != nil {
		t.Fatal(err)
	}
	s.insertInstanceID("romlin:button-primary", ble.Point{X: 360, Y: 80})
	s.Sel = []string{"screen"}
	a.sidebarTab = "Assets"
	full := newTester(a.view, 1440, 1000)
	saveSystemUIArtifact(t, full, "canvas-system-bound.png")
}

func TestCanvasTextStyleOneTransactionAndDescendantOverrides(t *testing.T) {
	s, _ := bindingConsumer(t)
	s.insertInstanceID("romlin:button-primary", ble.Point{X: 400, Y: 20})
	id := s.Sel[0]
	label := id + "/button-label"
	s.Sel = []string{"body", label, "screen"}
	before, _ := s.Doc.Bytes()
	steps := s.WS.UndoDepth()
	if err := s.applyTextStyle("romlin", "body"); err != nil {
		t.Fatal(err)
	}
	if s.WS.UndoDepth() != steps+1 {
		t.Fatal("text style must be exactly one undo step")
	}
	s.InvalidateLayout()
	for _, path := range []string{"body", label} {
		if got := s.FindPath(path).Node.Str("fontWeight"); got != "$romlin:type.body.weight" {
			t.Fatalf("%s weight = %s", path, got)
		}
	}
	ref := s.Doc.FindLocal(id)
	if ref.Value("descendants").(map[string]any)["button-label"].(map[string]any)["fontSize"] != "$romlin:type.body.size" {
		t.Fatal("instance style did not use descendant override")
	}
	if s.Doc.FindLocal("screen").Has("fontSize") {
		t.Fatal("style affected nontext selection")
	}
	if !s.WS.Undo() {
		t.Fatal("undo failed")
	}
	if raw, _ := s.Doc.Bytes(); !bytes.Equal(raw, before) {
		t.Fatal("style undo did not restore complete document")
	}
	if !s.WS.Redo() {
		t.Fatal("redo failed")
	}
}

func TestSystemRenameKeepsOldConsumersAndNestedBindings(t *testing.T) {
	s, path := bindingConsumer(t)
	library, err := ble.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	library.DesignSystem().Tokens["space.md"] = ble.TokenMetadata{DTCGType: "dimension", Unit: "px", Group: "Space"}
	library.Children[0].Set("padding", []any{"$space.md", 2.})
	library.Children[0].Set("descendants", map[string]any{"button-label": map[string]any{"type": "text", "id": "$space.md", "fill": map[string]any{"type": "color", "color": "$color.ink"}, "width": "$space.md", "content": "Use $space.md for gaps"}})
	library.DesignSystem().TextStyles["body"].Properties["letterSpacing"] = "$space.md"
	if err := library.RenameVariable("space.md", "space.medium"); err != nil {
		t.Fatal(err)
	}
	if library.Variables["space.md"].Value != "$space.medium" || library.DesignSystem().Tokens["space.md"].RenamedTo != "space.medium" || library.DesignSystem().Tokens["space.md"].Unit != "px" {
		t.Fatal("public alias lost its target or semantic metadata")
	}
	desc := library.Children[0].Value("descendants").(map[string]any)["button-label"].(map[string]any)
	if desc["id"] != "$space.md" || desc["content"] != "Use $space.md for gaps" || desc["width"] != "$space.medium" {
		t.Fatalf("rename did not distinguish exact bindings/identifiers/prose: %v", desc)
	}
	if library.DesignSystem().TextStyles["body"].Properties["letterSpacing"] != "$space.medium" {
		t.Fatal("recipe did not move")
	}
	s.Doc.FindLocal("screen").Set("width", "$romlin:space.md")
	consumerPath := filepath.Join(s.Doc.Dir(), "old.ble")
	saveBindingDocument(t, s.Doc, consumerPath)
	saveBindingDocument(t, library, path)
	f, err := os.Open(consumerPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	reopened, err := ble.Parse(f, filepath.Dir(consumerPath))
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
	s.insertInstanceID("romlin:button-primary", ble.Point{X: 20, Y: 20})
	id := s.Sel[0]
	if s.DocNode(s.FindPath(id)) == nil || s.DocNode(s.FindPath(id+"/button-label")) != nil {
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
	s.Doc.FindLocal(id).Set("theme", map[string]any{"mode": "Cabinet"})
	explicit, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	var explicitPayload clipPayload
	if err := json.Unmarshal([]byte(explicit), &explicitPayload); err != nil {
		t.Fatal(err)
	}
	explicitNode, err := ble.ParseNode(explicitPayload.Nodes[0])
	if err != nil || explicitNode.NodeTheme()["mode"] != "Cabinet" {
		t.Fatal("copy discarded explicit source node theme")
	}

	destination := filepath.Join(t.TempDir(), "designs")
	if err := os.MkdirAll(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(destination, "other.lib.ble")
	saveBindingDocument(t, ble.NewDesignSystem("Other"), other)
	d := ble.NewDocument()
	d.SetDir(destination)
	d.Themes = map[string][]string{"mode": {"Console", "Cabinet"}}
	d.Imports = map[string]string{"romlin": "other.lib.ble"}
	if err := d.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	dst := newCanvas(d)
	before, _ := d.Bytes()
	dst.pasteRaw(raw, false)
	if len(d.Children) != 1 || d.Children[0].RefID() != "romlin-2:button-primary" {
		t.Fatalf("paste lost qualified linkage: %v, %s", d.Children, dst.Status)
	}
	if got := d.Children[0].NodeTheme()["mode"]; got != "" {
		t.Fatalf("paste pinned an implicit source mode: %s", got)
	}
	if filepath.IsAbs(d.Imports["romlin-2"]) {
		t.Fatal("paste saved absolute import path")
	}
	if !dst.WS.Undo() {
		t.Fatal("undo paste")
	}
	if after, _ := d.Bytes(); !bytes.Equal(before, after) {
		t.Fatalf("paste undo did not restore imports/artwork: before %s, after %s", before, after)
	}
	if !dst.WS.Redo() {
		t.Fatal("redo paste")
	}
	path := filepath.Join(destination, "pasted.ble")
	saveBindingDocument(t, d, path)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	reopened, err := ble.Parse(f, destination)
	if err != nil {
		t.Fatal(err)
	}
	session := newCanvas(reopened)
	if fill := session.layout().Roots[0].Node.Str("fill"); fill != "$romlin-2:color.action.primary" {
		t.Fatalf("reopened fill lost library scope: %s", fill)
	}
	if color, err := reopened.Eval(session.layout().Roots[0].Node.Str("fill"), nil); err != nil || color != "#B5A8DC" {
		t.Fatalf("reopened binding: %v, %v", color, err)
	}
}

func TestClipboardTransitiveVariablesThemesAndAtomicReplacement(t *testing.T) {
	d := ble.NewDocument()
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}, "unrelated": {"Default", "Alternative"}}
	d.Variables = map[string]*ble.Variable{"base": {Type: "color", Value: []any{map[string]any{"value": "#FFFFFF", "theme": map[string]any{"mode": "Light"}}, map[string]any{"value": "#000000", "theme": map[string]any{"mode": "Dark"}}}}, "alias": {Type: "color", Value: "$base"}, "semantic": {Type: "color", Value: "$alias"}}
	d.AddChild(nil, ble.NewNode("paint", "rectangle", map[string]any{"width": 40., "height": 40., "fill": []any{map[string]any{"type": "color", "color": "$semantic"}}}))
	s := newCanvas(d)
	s.Sel = []string{"paint"}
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
	dst := ble.NewDocument()
	dst.SetDir(t.TempDir())
	dst.Themes = map[string][]string{"mode": {"Dark", "Light"}}
	dst.Variables = map[string]*ble.Variable{"base": {Type: "color", Value: "#FF0000"}, "alias": {Type: "color", Value: "$base"}, "semantic": {Type: "color", Value: "$alias"}}
	s2 := newCanvas(dst)
	s2.pasteRaw(raw, false)
	if len(dst.Children) != 1 || len(dst.Variables) != 6 {
		t.Fatalf("alias closure not carried/remapped: %v, %s", dst.Variables, s2.Status)
	}
	if !reflect.DeepEqual(dst.Themes["mode"], []string{"Dark", "Light"}) {
		t.Fatal("paste changed destination default mode")
	}
	color, err := dst.Eval(ble.PaintColor(dst.Children[0].Value("fill")), dst.NodeTheme(dst.Children[0]))
	if err != nil || color != "#000000" {
		t.Fatalf("copied aliases did not follow destination mode: %v,%v", color, err)
	}
	before, _ := dst.Bytes()
	steps := s2.WS.UndoDepth()
	invalid := clipPayload{Type: clipType, Nodes: []json.RawMessage{json.RawMessage(`{"id":"replacement","type":"ref","ref":"missing:button"}`)}, Imports: map[string]string{"missing": filepath.Join(t.TempDir(), "missing.ble")}}
	bad, _ := json.Marshal(invalid)
	s2.pasteRaw(string(bad), true)
	if after, _ := dst.Bytes(); !bytes.Equal(before, after) || s2.WS.UndoDepth() != steps {
		t.Fatal("failed replacement destroyed selected artwork/history")
	}
}

func TestInstanceDetachDeleteAndPortableAssets(t *testing.T) {
	s, path := bindingConsumer(t)
	lib, err := ble.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	lib.Children[0].Set("fill", map[string]any{"type": "image", "url": "art.png"})
	saveBindingDocument(t, lib, path)
	if err := s.Doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	s.insertInstanceID("romlin:button-primary", ble.Point{X: 20, Y: 20})
	id := s.Sel[0]
	a := &editorApp{cv: s}
	tt := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(6)).Children(func() { a.nodeInspector(s.FindPath(id)) })
	}, 330, 1200)
	chooseMenuItem(t, tt, "Layer actions", "Detach instance")
	detached := s.Doc.FindLocal(id)
	if detached == nil || detached.Type == "ref" {
		t.Fatal("selected instance did not detach")
	}
	uri := detached.Value("fill").(map[string]any)["url"].(string)
	if filepath.IsAbs(uri) || docpath.Canonical(filepath.Join(s.Doc.Dir(), uri)) != docpath.Canonical(filepath.Join(filepath.Dir(path), "art.png")) {
		t.Fatalf("detached asset is not portable: %s", uri)
	}
	if detached.Children()[0].Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("detach discarded qualified token bindings")
	}
	if !s.WS.Undo() {
		t.Fatal("undo detach")
	}
	s.InvalidateLayout()
	s.Sel = []string{id}
	s.deleteSelection()
	if s.Doc.FindLocal(id) != nil {
		t.Fatal("direct instance could not be deleted")
	}
	if !s.WS.Undo() {
		t.Fatal("undo instance delete")
	}
}

func TestSystemSaveRefreshAndExternalReloadPreserveConsumerHistory(t *testing.T) {
	s, path := bindingConsumer(t)
	lib, err := ble.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	source := newCanvas(lib)
	source.systemSavedPath = docpath.Canonical(path)
	source.systemSavedBytes, _ = os.ReadFile(path)
	oldHost := appTools
	appTools = newTestHost(map[string]*session.Session{path: source.Session, "consumer": s.Session})
	t.Cleanup(func() { appTools = oldHost })
	invalidations := 0
	s.Redraw = func() { invalidations++ }
	s.Sel = []string{"screen"}
	if err := s.bindProperty(s.FindPath("screen"), "fill", "$romlin:color.action.primary"); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if err := s.WS.EditSimple("Literal override", func(d *ble.Document) { d.FindLocal("body").Set("fill", "#112233") }); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Doc.Bytes()
	steps := s.WS.UndoDepth()
	s.Doc.ThemeOverride = ble.Theme{"mode": "Console"}
	if err := source.WS.EditSimple("Library color", func(d *ble.Document) { d.Variables["palette.accent"].Value = "#123456" }); err != nil {
		t.Fatal(err)
	}
	source.refreshSavedSystem(path, false, false)
	if invalidations != 1 {
		t.Fatal("unsaved system edit did not repaint consumer")
	}
	saveBindingDocument(t, lib, path)
	source.refreshSavedSystem(path, false, false)
	if invalidations != 1 {
		t.Fatal("saving what the consumer already shows repainted it again")
	}
	if color, err := s.Doc.Eval("$romlin:color.action.primary", nil); err != nil || color != "#123456" {
		t.Fatalf("save did not refresh binding: %v,%v", color, err)
	}
	if after, _ := s.Doc.Bytes(); !bytes.Equal(before, after) || s.WS.UndoDepth() != steps || s.Doc.FindLocal("body").Str("fill") != "#112233" {
		t.Fatal("refresh overwrote consumer edits/history")
	}
	if !s.WS.Undo() {
		t.Fatal("undo consumer")
	}
	if color, _ := s.Doc.Eval("$romlin:color.action.primary", nil); color != "#123456" {
		t.Fatal("canvas undo undid saved library")
	}
	if s.Doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("canvas undo reset active mode")
	}
	if !source.WS.Undo() {
		t.Fatal("library undo failed")
	}
	saveBindingDocument(t, lib, path)
	source.WS.Dirty = false // a save clears it; the file is then what consumers read
	source.refreshSavedSystem(path, false, false)
	if color, _ := s.Doc.Eval("$romlin:color.action.primary", nil); color != "#B5A8DC" {
		t.Fatal("library undo followed by save did not refresh consumer")
	}

	current, _ := s.Doc.Bytes()
	currentSteps := s.WS.UndoDepth()
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadLibraries(); err == nil || !strings.Contains(s.LibraryError, "last loaded") || s.Status != s.LibraryError {
		t.Fatal("failed reload did not label retained cache")
	}
	if after, _ := s.Doc.Bytes(); !bytes.Equal(current, after) || s.WS.UndoDepth() != currentSteps {
		t.Fatal("failed external reload mutated consumer")
	}
	lib.Variables["palette.accent"].Value = "#654321"
	saveBindingDocument(t, lib, path)
	if err := s.ReloadLibraries(); err != nil || s.LibraryError != "" {
		t.Fatalf("external reload: %v, %s", err, s.LibraryError)
	}
	if color, _ := s.Doc.Eval("$romlin:color.action.primary", nil); color != "#654321" {
		t.Fatal("external reload did not update bound value")
	}
}
