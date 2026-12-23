package editor

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bindingProject is a registered project with a design system (Acme, a brand
// colour per mode), a vendored Kit library whose Button fills with $primary,
// and two mockups that use the library, all open in a headless tool host.
type bindingProject struct {
	t                *testing.T
	project          projects.Project
	store            libraries.Store
	h                *toolhost.Host
	systemPath       string
	library          projects.VendoredLibrary
	home, settings   *session.Session
	homePath         string
	settingsFilePath string
}

var (
	lightBrand = color.RGBA{0x1F, 0x6F, 0xEB, 0xFF}
	darkBrand  = color.RGBA{0xFF, 0xB7, 0x03, 0xFF}
	libDefault = color.RGBA{0x25, 0x63, 0xEB, 0xFF}
)

func newBindingProject(t *testing.T) *bindingProject {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := docpath.Canonical(t.TempDir())
	registered, _, err := projects.Register(nil, "Acme", root)
	if err != nil {
		t.Fatal(err)
	}
	b := &bindingProject{t: t, project: registered[0]}
	if err := projects.Initialize(b.project); err != nil {
		t.Fatal(err)
	}
	system := ble.NewDesignSystem("Acme")
	system.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	system.Variables = map[string]*ble.Variable{
		"brand": {Type: "color", Value: []any{
			map[string]any{"value": "#1F6FEB", "theme": map[string]any{"mode": "Light"}},
			map[string]any{"value": "#FFB703", "theme": map[string]any{"mode": "Dark"}},
		}},
		"ink": {Type: "color", Value: "#101010"},
	}
	b.systemPath = filepath.Join(projects.DesignDir(root), "Acme.lib.ble")
	data, err := system.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.systemPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	b.store = store
	global := libraryWithButton(t, store, "Kit")
	if b.library, err = projects.AddLibrary(b.project, store, global.ID); err != nil {
		t.Fatal(err)
	}
	b.h = toolhost.NewHeadlessHost(&b.project, toolhost.RefuseToAsk)
	for _, name := range []string{"Home.ble", "Settings.ble"} {
		path := writeMockup(t, b.project, name)
		ws := ble.NewWorkspace(readMockup(t, path))
		alias, err := ws.UseLibrary(b.library.Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ws.Instantiate(alias+":button", nil, 10, 10); err != nil {
			t.Fatal(err)
		}
		data, _ := ws.Doc.Bytes()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := b.h.OpenHeadless(path); err != nil {
			t.Fatal(err)
		}
		if name == "Home.ble" {
			b.homePath, b.home = path, b.h.Session(path)
		} else {
			b.settingsFilePath, b.settings = path, b.h.Session(path)
		}
	}
	for _, path := range []string{b.systemPath, b.library.Path} {
		if _, err := b.h.OpenHeadless(path); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func (b *bindingProject) pixel(s *session.Session, mode string) color.RGBA {
	b.t.Helper()
	s.Doc.ThemeOverride = nil
	if mode != "" {
		s.Doc.ThemeOverride = ble.Theme{"mode": mode}
	}
	return pixelAt(s.Doc, 30, 30)
}

func (b *bindingProject) bind(token, system string) { //nolint:unparam // test helper kept general
	b.t.Helper()
	err := b.h.EditLibrary(b.library.Path, func(ws *ble.Workspace) error {
		return ws.BindContract(b.systemPath, map[string]ble.BindingTarget{token: {Token: system}})
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

func TestBoundLibraryFollowsDesignSystemLiveAndPerMode(t *testing.T) {
	b := newBindingProject(t)
	for _, s := range []*session.Session{b.home, b.settings} {
		if got := b.pixel(s, ""); got != libDefault {
			t.Fatalf("unbound Button = %v, want the library default %v", got, libDefault)
		}
	}

	b.bind("primary", "brand")
	for name, s := range map[string]*session.Session{"Home": b.home, "Settings": b.settings} {
		if got := b.pixel(s, ""); got != lightBrand {
			t.Fatalf("%s default mode Button = %v, want %v", name, got, lightBrand)
		}
		if got := b.pixel(s, "Light"); got != lightBrand {
			t.Fatalf("%s Light = %v", name, got)
		}
		if got := b.pixel(s, "Dark"); got != darkBrand {
			t.Fatalf("%s Dark = %v, want the design system's dark value %v", name, got, darkBrand)
		}
	}
	vendored := b.h.Session(b.library.Path).Doc
	meta := vendored.ComponentLibrary()
	if hash, _ := vendored.ComponentLibraryHash(); hash != meta.Source.ContentHash {
		t.Fatal("binding made the vendored copy look locally modified")
	}
	if vendored.Variables["radius"].Value == nil || vendored.Variables["font-sans"].Value != "Inter" {
		t.Fatal("unbound tokens lost their defaults")
	}

	// editing brand in the design system recolours every mockup
	ds := b.h.Session(b.systemPath)
	err := ds.WS.Edit("Change brand", func(d *ble.Document) error {
		return d.SetVariableThemeValue("brand", ble.Theme{"mode": "Light"}, "#FF0000")
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.Save(); err != nil {
		t.Fatal(err)
	}
	red := color.RGBA{0xFF, 0, 0, 0xFF}
	for name, s := range map[string]*session.Session{"Home": b.home, "Settings": b.settings} {
		if got := b.pixel(s, "Light"); got != red {
			t.Fatalf("%s after editing brand = %v, want %v", name, got, red)
		}
		if got := b.pixel(s, "Dark"); got != darkBrand {
			t.Fatalf("%s Dark changed with the Light edit: %v", name, got)
		}
	}
}

func TestBindingEditsUndoAndRedoOnTheOpenLibrary(t *testing.T) {
	b := newBindingProject(t)
	lib := b.h.Session(b.library.Path)
	b.bind("primary", "brand")
	if got := b.pixel(b.home, "Light"); got != lightBrand {
		t.Fatalf("bound = %v", got)
	}
	if !lib.WS.Undo() {
		t.Fatal("binding is not on the undo stack")
	}
	if err := lib.Save(); err != nil {
		t.Fatal(err)
	}
	if got := b.pixel(b.home, "Light"); got != libDefault {
		t.Fatalf("after undo = %v, want the default %v", got, libDefault)
	}
	if len(lib.Doc.Imports) != 0 || lib.Doc.ComponentLibrary().Bindings != nil {
		t.Fatalf("undo left the binding behind: %v", lib.Doc.Imports)
	}
	if !lib.WS.Redo() {
		t.Fatal("redo unavailable")
	}
	if err := lib.Save(); err != nil {
		t.Fatal(err)
	}
	if got := b.pixel(b.home, "Dark"); got != darkBrand {
		t.Fatalf("after redo = %v", got)
	}
	// unbinding restores the default exactly, and is undoable too
	err := b.h.EditLibrary(b.library.Path, func(ws *ble.Workspace) error { return ws.UnbindContract("primary") })
	if err != nil {
		t.Fatal(err)
	}
	if got := b.pixel(b.home, "Light"); got != libDefault {
		t.Fatalf("after unbind = %v", got)
	}
	if !lib.WS.Undo() {
		t.Fatal("unbinding is not undoable")
	}
}

func TestBindingEditsClosedLibraryFile(t *testing.T) {
	b := newBindingProject(t)
	b.h.UnregisterSession(b.library.Path, b.h.Session(b.library.Path))
	b.bind("primary", "brand")
	doc := readMockup(t, b.library.Path)
	if doc.Variables["primary"].Value != "$Acme:brand" && doc.Variables["primary"].Value != "$acme:brand" {
		t.Fatalf("file not rewritten: %v", doc.Variables["primary"].Value)
	}
	if got := b.pixel(b.home, "Dark"); got != darkBrand {
		t.Fatalf("open mockup did not follow a closed library's binding: %v", got)
	}
}

func TestBindingSurvivesProjectMove(t *testing.T) {
	b := newBindingProject(t)
	b.bind("primary", "brand")
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(b.project.Path, moved); err != nil {
		t.Fatal(err)
	}
	reopened := readMockup(t, filepath.Join(projects.DesignDir(moved), "Home.ble"))
	if errs := reopened.LibErrors(); len(errs) != 0 {
		t.Fatal(errs)
	}
	reopened.ThemeOverride = ble.Theme{"mode": "Dark"}
	if got := pixelAt(reopened, 30, 30); got != darkBrand {
		t.Fatalf("after move = %v", got)
	}
}

func TestStopUsingLibrary(t *testing.T) {
	b := newBindingProject(t)
	ws := b.home.WS
	err := ws.StopUsingLibrary(b.library.Path)
	if err == nil || !strings.Contains(err.Error(), "still used by") {
		t.Fatalf("a library with instances was dropped: %v", err)
	}
	for _, n := range ws.Doc.Children {
		if n.Type == "ref" {
			if err := ws.Delete(n); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := ws.StopUsingLibrary(b.library.Path); err != nil {
		t.Fatal(err)
	}
	if ws.Doc.ImportsPath(b.library.Path) {
		t.Fatal("the import stayed")
	}
	if !ws.Undo() || !ws.Doc.ImportsPath(b.library.Path) {
		t.Fatal("stop using is not undoable")
	}
	// the library can now be removed only once every design lets go
	if err := projects.RemoveLibrary(b.project, b.library.Slug); err == nil {
		t.Fatal("removal ignored the remaining importers")
	}
}

func TestRenamingABoundTokenLeavesTheLibraryFileAlone(t *testing.T) {
	b := newBindingProject(t)
	b.bind("primary", "brand")
	consumers, err := b.h.SystemConsumers(b.systemPath)
	if err != nil {
		t.Fatal(err)
	}
	if uses := toolhost.TokenUses(consumers, "brand"); len(uses) != 1 || uses[0].FilePath != b.library.Path {
		t.Fatalf("the bound library is not reported as a consumer of brand: %+v", uses)
	}
	if bound, _ := projects.LibrariesBoundTo(b.project, b.systemPath); len(bound) != 1 {
		t.Fatalf("bound libraries = %v", bound)
	}
	libBefore, err := os.ReadFile(b.library.Path)
	if err != nil {
		t.Fatal(err)
	}
	ds := b.h.Session(b.systemPath)
	if err := ds.WS.Edit("Rename token", func(d *ble.Document) error { return d.RenameVariable("brand", "brand-500") }); err != nil {
		t.Fatal(err)
	}
	if _, failed := b.h.RenameInConsumers(consumers, []toolhost.TokenRename{{From: "brand", To: "brand-500"}}); len(failed) != 0 {
		t.Fatalf("rename: %v", failed)
	}
	// The design system has not been saved: the library must not point at a
	// token the file on disk does not have, or one that undo takes away.
	libAfter, _ := os.ReadFile(b.library.Path)
	if string(libAfter) != string(libBefore) {
		t.Fatal("renaming a token rewrote the bound library before the design system was saved")
	}
	if !ds.WS.Undo() {
		t.Fatal("nothing to undo in the design system")
	}
	vendored := b.h.Session(b.library.Path).Doc
	if issue := vendored.BindingIssue("primary"); issue != "" {
		t.Fatalf("after undoing the rename the binding is broken: %s", issue)
	}
	if !ds.WS.Redo() {
		t.Fatal("nothing to redo")
	}
	if err := ds.Save(); err != nil {
		t.Fatal(err)
	}
	// The saved system keeps the old name as an alias, so the binding resolves.
	if got := pixelAt(readMockup(t, b.homePath), 30, 30); got != lightBrand {
		t.Fatalf("mockup after the saved rename = %v, want %v", got, lightBrand)
	}
	if issue := b.h.Session(b.library.Path).Doc.BindingIssue("primary"); issue != "" {
		t.Fatalf("binding after the saved rename: %s", issue)
	}
}

func TestBindingEditorOnProjectLibraries(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	b := newBindingProject(t)
	// the design system also offers a same-named token for auto-match
	sys := b.h.Session(b.systemPath)
	if err := sys.WS.Edit("Add primary", func(d *ble.Document) error {
		d.Variables["primary"] = &ble.Variable{Type: "color", Value: "#7A3EF2"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := sys.Save(); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: []projects.Project{b.project}}
	tt := projectLibrariesTester(d, 900)
	chooseMenuItem(t, tt, "Actions for Kit", "Bind tokens")
	if !tt.HasText("$primary") || !tt.HasText("$radius") || !tt.HasText("color · default · #2563EB") {
		t.Fatalf("contract rows missing: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "binding-editor-unbound.png")

	if err := tt.Click("Auto-match Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("$primary  →  primary") {
		t.Fatalf("no proposal: %v", tt.Texts())
	}
	if doc := readMockup(t, b.library.Path); doc.ComponentLibrary().Bindings != nil {
		t.Fatal("auto-match bound without confirmation")
	}
	saveLibraryShot(t, tt, "binding-editor-proposals.png")
	if err := tt.Click("Accept primary to primary"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("color · bound to primary · #7A3EF2") {
		t.Fatalf("not bound: %v", tt.Texts())
	}
	// a mockup opened now (the dashboard has no open sessions) renders the design system's colour
	if got := pixelAt(readMockup(t, b.homePath), 30, 30); got != (color.RGBA{0x7A, 0x3E, 0xF2, 0xFF}) {
		t.Fatalf("mockup did not take the bound colour: %v", got)
	}
	saveLibraryShot(t, tt, "binding-editor-bound.png")
}
