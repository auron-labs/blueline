package projects

import (
	"errors"
	"maquette/internal/appdata"
	"maquette/internal/libraries"
	"maquette/internal/mqt"
	"os"
	"path/filepath"
	"testing"
)

type updateFixture struct {
	t          *testing.T
	project    Project
	store      libraries.Store
	global     libraries.Library
	vendored   VendoredLibrary
	systemPath string
}

const mockupJSON = `{"version":"1","imports":{"kit":"libraries/kit/kit.lib.mqt"},"children":[
 {"id":"inst","type":"ref","ref":"kit:button","descendants":{"label":{"content":"Go"}}}]}`

func newUpdateFixture(t *testing.T) *updateFixture {
	t.Helper()
	p, store, global := vendorFixture(t)
	f := &updateFixture{t: t, project: p, store: store, global: global}
	f.editGlobal(func(d *mqt.Document) {
		d.AddChild(nil, &mqt.Node{ID: "button", Type: "frame", Props: map[string]any{"name": "Button", "reusable": true, "fill": "$primary"}})
		d.AddChild(d.FindLocal("button"), &mqt.Node{ID: "label", Type: "text", Props: map[string]any{"content": "Button"}})
	})
	var err error
	if f.vendored, err = AddLibrary(p, store, global.ID); err != nil {
		t.Fatal(err)
	}
	system := mqt.NewDesignSystem("Acme")
	system.Variables = map[string]*mqt.Variable{"brand": {Type: "color", Value: "#1F6FEB"}, "ink": {Type: "number", Value: 4}}
	f.systemPath = filepath.Join(DesignDir(p.Path), "Acme.lib.mqt")
	f.write(f.systemPath, system)
	if err := os.WriteFile(filepath.Join(DesignDir(p.Path), "Home.mqt"), []byte(mockupJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *updateFixture) write(path string, d *mqt.Document) {
	f.t.Helper()
	data, err := d.Bytes()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := appdata.WriteFileAtomic(path, data, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// editGlobal changes the global library and saves it, as the library editor does.
func (f *updateFixture) editGlobal(fn func(*mqt.Document)) {
	f.t.Helper()
	_, doc, err := f.store.Read(f.global.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	fn(doc)
	if err := libraries.Save(f.global.Path, doc); err != nil {
		f.t.Fatal(err)
	}
}

func (f *updateFixture) vendoredDoc() *mqt.Document {
	f.t.Helper()
	d, err := parseFile(f.vendored.Path)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *updateFixture) bind(targets map[string]mqt.BindingTarget) {
	f.t.Helper()
	ws := mqt.NewWorkspace(f.vendoredDoc())
	if err := ws.BindContract(f.systemPath, targets); err != nil {
		f.t.Fatal(err)
	}
	f.write(f.vendored.Path, ws.Doc)
}

func (f *updateFixture) status() LibraryStatus {
	f.t.Helper()
	lib := readVendored(f.vendored.Dir)
	s, err := CheckLibrary(lib, f.store)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func TestLibraryUpdateDiffAndApplyKeepsBindings(t *testing.T) {
	f := newUpdateFixture(t)
	f.bind(map[string]mqt.BindingTarget{"primary": {Token: "brand"}, "radius": {Literal: num("4")}})
	if s := f.status(); !s.UpToDate() {
		t.Fatalf("a bound copy must read as up to date, got %+v", s)
	}

	f.editGlobal(func(d *mqt.Document) {
		d.FindLocal("button").Set("fill", "#FF0000")
		if err := d.AddContractToken("accent", "color", "", "#FF8800"); err != nil {
			t.Fatal(err)
		}
		d.Variables["primary"].Value = "#111111" // the library's own default moves too
	})
	s := f.status()
	if !s.UpdateAvailable || s.LocallyModified || s.SourceMissing {
		t.Fatalf("status %+v", s)
	}
	plan, err := PlanLibraryUpdate(f.project, f.store, f.vendored.Slug)
	if err != nil {
		t.Fatal(err)
	}
	d := plan.Diff
	if len(d.ComponentsChanged) != 1 || d.ComponentsChanged[0].ID != "button" || d.ComponentsChanged[0].Name != "Button" {
		t.Fatalf("changed components %+v", d.ComponentsChanged)
	}
	if len(d.TokensAdded) != 1 || d.TokensAdded[0].Name != "accent" {
		t.Fatalf("added tokens %+v", d.TokensAdded)
	}
	if len(d.TokensDefaultChanged) != 1 || d.TokensDefaultChanged[0].Name != "primary" || d.TokensDefaultChanged[0].To != "#111111" {
		t.Fatalf("default changes %+v", d.TokensDefaultChanged)
	}
	if len(plan.Breaking) != 0 || len(plan.BindingLosses) != 0 {
		t.Fatalf("nothing should break: %+v %+v", plan.Breaking, plan.BindingLosses)
	}

	res, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Library.Path != f.vendored.Path || len(res.Dropped) != 0 || res.ToRevision <= res.FromRevision {
		t.Fatalf("result %+v", res)
	}
	doc := f.vendoredDoc()
	meta := doc.ComponentLibrary()
	if b := meta.Bindings["primary"]; b.Value != "$"+meta.BindingImport.Alias+":brand" || b.Default != "#111111" {
		t.Fatalf("primary binding %+v: it must be kept and its default re-read from the new revision", b)
	}
	if _, bound := meta.Bindings["accent"]; bound || doc.Variables["accent"].Value != "#FF8800" {
		t.Fatalf("a new token must fall back to its default: %+v %v", meta.Bindings, doc.Variables["accent"])
	}
	if doc.FindLocal("button").Str("fill") != "#FF0000" {
		t.Fatal("the component was not updated")
	}
	if s := f.status(); !s.UpToDate() || s.Source.Revision != res.ToRevision {
		t.Fatalf("after applying: %+v", s)
	}
	if hash, _ := doc.ComponentLibraryHash(); hash != meta.Source.ContentHash {
		t.Fatal("the updated copy must hash like its source")
	}
	if _, err := os.Stat(filepath.Join(f.vendored.Dir, "logo.png")); err != nil {
		t.Fatalf("assets: %v", err)
	}
	if entries, _ := os.ReadDir(vendoredDir(f.project.Path)); len(entries) != 1 {
		t.Fatalf("staging folders left behind: %v", entries)
	}
}

func num(s string) any {
	v, _ := mqt.ParseLiteral("number", s)
	return v
}

func TestLibraryUpdateFlagsBreakingUsagesBeforeApplying(t *testing.T) {
	f := newUpdateFixture(t)
	f.editGlobal(func(d *mqt.Document) { d.FindLocal("label").ID = "title" })
	plan, err := PlanLibraryUpdate(f.project, f.store, f.vendored.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Breaking) != 1 || plan.Breaking[0].Design != "Home" || len(plan.Breaking[0].Usages) != 1 ||
		plan.Breaking[0].Usages[0].Path != "label" || plan.Breaking[0].Usages[0].Removed() {
		t.Fatalf("an override on a removed descendant must be flagged: %+v", plan.Breaking)
	}

	f.editGlobal(func(d *mqt.Document) {
		d.Children = nil
		d.AddChild(nil, &mqt.Node{ID: "card", Type: "frame", Props: map[string]any{"reusable": true, "name": "Card"}})
	})
	plan, err = PlanLibraryUpdate(f.project, f.store, f.vendored.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diff.ComponentsRemoved) != 1 || plan.Diff.ComponentsRemoved[0].ID != "button" || len(plan.Diff.ComponentsAdded) != 1 {
		t.Fatalf("diff %+v", plan.Diff)
	}
	if len(plan.Breaking) != 1 || !plan.Breaking[0].Usages[0].Removed() || plan.Breaking[0].Usages[0].Component != "kit:button" {
		t.Fatalf("a removed component in use must be flagged: %+v", plan.Breaking)
	}
	// the mockup is untouched until the update is applied
	if data, _ := os.ReadFile(filepath.Join(DesignDir(f.project.Path), "Home.mqt")); string(data) != mockupJSON {
		t.Fatal("planning changed a mockup")
	}
}

func TestLibraryUpdateReportsDroppedBindings(t *testing.T) {
	f := newUpdateFixture(t)
	f.bind(map[string]mqt.BindingTarget{"primary": {Token: "brand"}, "font-sans": {Literal: "Roboto"}, "radius": {Literal: num("4")}})
	f.editGlobal(func(d *mqt.Document) {
		if err := d.RetypeContractToken("primary", "number"); err != nil {
			t.Fatal(err)
		}
		if err := d.RemoveContractToken("font-sans", true); err != nil {
			t.Fatal(err)
		}
	})
	plan, err := PlanLibraryUpdate(f.project, f.store, f.vendored.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diff.TokensRetyped) != 1 || len(plan.Diff.TokensRemoved) != 1 || len(plan.BindingLosses) != 2 {
		t.Fatalf("plan %+v", plan)
	}
	res, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, false)
	if err != nil {
		t.Fatal(err)
	}
	dropped := map[string]string{}
	for _, l := range res.Dropped {
		dropped[l.Token] = l.Reason
	}
	if dropped["primary"] == "" || dropped["font-sans"] == "" || len(dropped) != 2 {
		t.Fatalf("dropped %+v", res.Dropped)
	}
	meta := f.vendoredDoc().ComponentLibrary()
	if _, ok := meta.Bindings["primary"]; ok || len(meta.Bindings) != 1 || meta.Bindings["radius"].Value != num("4") {
		t.Fatalf("a binding that no longer type-checks must not be kept: %+v", meta.Bindings)
	}
	if s := f.status(); !s.UpToDate() {
		t.Fatalf("status %+v", s)
	}

	// With every binding to the design system gone, the import goes too.
	f.editGlobal(func(d *mqt.Document) { d.Variables["radius"].Value = num("1") })
	if _, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, false); err != nil {
		t.Fatal(err)
	}
	if doc := f.vendoredDoc(); len(doc.Imports) != 0 || doc.ComponentLibrary().BindingImport != nil {
		t.Fatalf("stale design-system import: %v", doc.Imports)
	}
}

func TestLibraryUpdateNeedsConfirmationToOverwriteLocalChanges(t *testing.T) {
	f := newUpdateFixture(t)
	doc := f.vendoredDoc()
	doc.AddChild(nil, &mqt.Node{ID: "local", Type: "frame", Props: map[string]any{"reusable": true}})
	f.write(f.vendored.Path, doc)
	f.editGlobal(func(d *mqt.Document) { d.FindLocal("button").Set("fill", "#FF0000") })
	if s := f.status(); !s.LocallyModified || !s.UpdateAvailable {
		t.Fatalf("status %+v", s)
	}
	var modified *LocallyModifiedError
	if _, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, false); !errors.As(err, &modified) {
		t.Fatalf("local changes were overwritten without confirmation: %v", err)
	}
	if f.vendoredDoc().FindLocal("local") == nil {
		t.Fatal("a refused update changed the copy")
	}
	if _, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, true); err != nil {
		t.Fatal(err)
	}
	if after := f.vendoredDoc(); after.FindLocal("local") != nil || !f.status().UpToDate() {
		t.Fatal("the confirmed update did not replace the copy")
	}
	if _, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, true); err == nil {
		t.Fatal("applying to an up to date copy should say so")
	}
}

func TestLibraryStatusSourceMissing(t *testing.T) {
	f := newUpdateFixture(t)
	if err := f.store.Delete(f.global.ID); err != nil {
		t.Fatal(err)
	}
	if s := f.status(); !s.SourceMissing || s.UpToDate() || s.UpdateAvailable {
		t.Fatalf("status %+v", s)
	}
	if _, err := ApplyLibraryUpdate(f.project, f.store, f.vendored.Slug, true); err == nil {
		t.Fatal("update without a source")
	}
	if n := LibrariesWithUpdates(f.project, f.store); n != 0 {
		t.Fatalf("updates = %d", n)
	}
}
