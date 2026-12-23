package editor

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// consumerFixture is a system with a color.brand token and three designs in a
// project served by a headless tool host: Home (open, imports the system as
// Romlin), Settings (closed, imports it as ui) and Plain (closed, imports
// nothing).
type consumerFixture struct {
	t                     *testing.T
	h                     *toolhost.Host
	s                     *session.Session
	path                  string
	home, settings, plain string
}

func (f *consumerFixture) call(name string, args map[string]any) map[string]any {
	f.t.Helper()
	payload, err := json.Marshal(args)
	if err != nil {
		f.t.Fatal(err)
	}
	result, err := f.h.Call(name, payload)
	if err != nil {
		f.t.Fatal(err)
	}
	out, _ := result.(map[string]any)
	return out
}

func (f *consumerFixture) addToken(name, value string) {
	f.t.Helper()
	f.call("update_design_system", map[string]any{"filePath": f.path, "operations": []map[string]any{
		{"op": "addToken", "name": name, "type": "color", "value": value},
	}})
}

func newConsumerFixture(t *testing.T) *consumerFixture {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := docpath.Canonical(t.TempDir())
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	f := &consumerFixture{t: t, path: writeSystemFixture(t, filepath.Join(root, ".blueline"), "Romlin")}
	f.h = toolhost.NewHeadlessHost(&project, toolhost.RefuseToAsk)
	if _, err := f.h.OpenHeadless(f.path); err != nil {
		t.Fatal(err)
	}
	f.s = f.h.Session(f.path)
	f.addToken("color.brand", "#1F6FEB")
	f.addToken("color.spare", "#222222")
	f.call("save", map[string]any{"filePath": f.path})
	f.home = f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})["filePath"].(string)
	f.call("execute", map[string]any{"filePath": f.home, "input": "doc.create('rectangle',{id:'card',width:8,height:8,fill:'$Romlin:color.brand'}); doc.create('rectangle',{id:'spare',width:8,height:8,fill:'$Romlin:color.spare'})"})
	dir := filepath.Dir(f.path)
	f.settings = filepath.Join(dir, "Settings.ble")
	f.plain = filepath.Join(dir, "Plain.ble")
	settings := `{"version":"1","imports":{"ui":"Romlin.lib.ble"},"blueline":{"schemaVersion":1,"designSystemAlias":"ui"},"children":[
	 {"id":"bar","type":"rectangle","width":8,"height":8,"fill":"$ui:color.brand","stroke":"$ui:color.brand","strokeWidth":1},
	 {"id":"inst","type":"ref","ref":"ui:button","descendants":{"x":{"fill":"$ui:color.brand"}}},
	 {"id":"spare","type":"rectangle","width":8,"height":8,"fill":"$ui:color.spare"}]}`
	if err := os.WriteFile(f.settings, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.plain, []byte(`{"version":"1","children":[{"id":"r","type":"rectangle","width":8,"height":8,"fill":"$color.brand"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func docBytes(t *testing.T, s *session.Session) string {
	t.Helper()
	data, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fillOf(t *testing.T, s *session.Session, id string) any {
	t.Helper()
	node := s.Doc.Find(id)
	if node == nil {
		t.Fatalf("no node %s", id)
	}
	return node.Value("fill")
}

func fillsOf(s *session.Session) []any {
	var fills []any
	s.Doc.EachNode(func(n *ble.Node) bool {
		if fill, ok := n.Get("fill"); ok {
			fills = append(fills, fill)
		}
		return true
	})
	return fills
}

type pathDocument struct{ path string }

func (d pathDocument) Path() string                                  { return d.path }
func (d pathDocument) State() mygo.DocumentState                     { return mygo.DocumentState{Path: d.path} }
func (d pathDocument) Close()                                        {}
func (d pathDocument) Select()                                       {}
func (d pathDocument) Rename(string) error                           { return nil }
func (d pathDocument) Window() *mygo.Window                          { return nil }
func (d pathDocument) OnStateChange(func(mygo.DocumentState)) func() { return func() {} }

// catalogueOnProject shows the fixture's system in the catalogue, with the tool host the editor would use.
func catalogueOnProject(t *testing.T, f *consumerFixture) (*editorApp, *ui.Tester) {
	t.Helper()
	before, prefs := appTools, appPrefs
	appTools = f.h
	t.Cleanup(func() { appTools, appPrefs = before, prefs })
	appPrefs.Appearance = "dark"
	a := &editorApp{cv: canvasOn(f.s), doc: pathDocument{f.path}}
	a.cv.InvalidateLayout()
	tt := newTester(a.view, 1440, 900)
	if err := tt.Click("Colours"); err != nil {
		t.Fatal(err)
	}
	return a, tt
}

func renameInCatalogue(t *testing.T, tt *ui.Tester, from, to string) {
	t.Helper()
	if err := tt.Click("$" + from); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Rename token "+from, to)
	tt.Key(0, ui.KeyEnter)
}

func TestCatalogueRenameOffersTheDesignsThatUseTheToken(t *testing.T) {
	f := newConsumerFixture(t)
	a, tt := catalogueOnProject(t, f)
	home, depth := f.h.Session(f.home), f.s.WS.UndoDepth()

	renameInCatalogue(t, tt, "color.brand", "color.primary")
	if f.s.Doc.Variables["color.primary"] != nil || f.s.WS.UndoDepth() != depth {
		t.Fatal("the system was renamed before the user chose")
	}
	for _, label := range []string{"Rename in 2 designs too", "Only in this system"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("no %q choice; texts %v", label, tt.Texts())
		}
	}
	if err := tt.Click("Rename in 2 designs too"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if f.s.Doc.Variables["color.primary"] == nil {
		t.Fatal("the system was not renamed")
	}
	settings := f.h.Session(f.settings)
	if settings == nil || fillOf(t, settings, "bar") != "$ui:color.primary" || fillsOf(home)[0] != "$Romlin:color.primary" {
		t.Fatalf("designs not rewritten: %v", fillsOf(home))
	}
	if a.catalogue.prompt == nil || a.catalogue.prompt.message != "Renamed in 2 designs." {
		t.Fatalf("outcome %+v", a.catalogue.prompt)
	}
}

func TestCatalogueRenameOnlyInTheSystemLeavesDesignsAlone(t *testing.T) {
	f := newConsumerFixture(t)
	_, tt := catalogueOnProject(t, f)
	home := f.h.Session(f.home)
	before := docBytes(t, home)

	renameInCatalogue(t, tt, "color.brand", "color.primary")
	if err := tt.Click("Only in this system"); err != nil {
		t.Fatal(err)
	}
	if f.s.Doc.Variables["color.primary"] == nil || docBytes(t, home) != before || f.h.Session(f.settings) != nil {
		t.Fatal("designs changed or the system was not renamed")
	}
}

func TestCatalogueRenameOfAnUnusedTokenNeedsNoChoice(t *testing.T) {
	f := newConsumerFixture(t)
	f.addToken("color.unused", "#010203")
	a, tt := catalogueOnProject(t, f)
	renameInCatalogue(t, tt, "color.unused", "color.idle")
	if f.s.Doc.Variables["color.idle"] == nil || a.catalogue.prompt != nil {
		t.Fatalf("prompt %+v", a.catalogue.prompt)
	}
}

func TestCatalogueRemovalNamesTheDesignsThatStillUseTheToken(t *testing.T) {
	f := newConsumerFixture(t)
	f.addToken("color.unused", "#010203")
	a, tt := catalogueOnProject(t, f)
	home := f.h.Session(f.home)
	before := docBytes(t, home)

	if err := tt.Click("$color.unused"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete token"); err != nil {
		t.Fatal(err)
	}
	if f.s.Doc.Variables["color.unused"] != nil || a.catalogue.prompt != nil {
		t.Fatal("an unused token was not removed at once")
	}

	if err := tt.Click("$color.brand"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete token"); err != nil {
		t.Fatal(err)
	}
	if f.s.Doc.Variables["color.brand"] == nil {
		t.Fatal("a token designs use was removed without asking")
	}
	if _, ok := tt.Find("Still used in Home (1), Settings (2). Those designs will show it as missing."); !ok {
		t.Fatalf("no report of the designs; texts %v", tt.Texts())
	}
	if err := tt.Click("Remove token"); err != nil {
		t.Fatal(err)
	}
	if f.s.Doc.Variables["color.brand"] != nil {
		t.Fatal("the token was not removed")
	}
	if docBytes(t, home) != before || f.h.Session(f.settings) != nil {
		t.Fatal("removal changed a design")
	}
}

func TestCatalogueModeRenameReachesTheDesignsThatNameIt(t *testing.T) {
	f := newConsumerFixture(t)
	f.call("execute", map[string]any{"filePath": f.home, "input": "doc.create('frame',{id:'tv',width:8,height:8,theme:{mode:'Console'}})"})
	_, tt := catalogueOnProject(t, f)
	home := f.h.Session(f.home)

	for _, label := range []string{"Options for mode Console", "Rename"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	replaceCatalogueInput(t, tt, "Rename mode Console", "Couch")
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("Rename in 1 design too"); err != nil {
		t.Fatalf("%v; texts %v", err, tt.Texts())
	}
	if !slices.Equal(f.s.Doc.Themes["mode"], []string{"Cabinet", "Couch"}) {
		t.Fatalf("system modes %v", f.s.Doc.Themes)
	}
	if home.Doc.Find("tv").NodeTheme()["mode"] != "Couch" || home.Doc.UsesTheme("mode", "Console") {
		t.Fatalf("design still names the old mode: %s", docBytes(t, home))
	}
}
