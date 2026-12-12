package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func writeSystemFixture(t *testing.T, dir, name string) string {
	t.Helper()
	d := ble.NewDesignSystem(name)
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.AddChild(nil, ble.NewNode("button", "frame", map[string]any{"reusable": true, "width": 120, "height": 40}))
	path := filepath.Join(dir, name+".lib.ble")
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDesignSystemMetadataRoundtripCloneAndUndo(t *testing.T) {
	source := `{"version":"1","blueline":{"schemaVersion":1,"designSystem":{"title":"Romlin","overview":"Neutral artwork","tokens":{"space.md":{"group":"Spacing","description":"Default gap","dtcgType":"dimension","unit":"px","renamedTo":"space.medium"}},"textStyles":{"body":{"group":"Text","description":"Body copy","properties":{"fontSize":"$type.body.size"}}},"components":{"button":{"group":"Actions","description":"Main action"}}}},"children":[]}`
	doc, err := ble.Parse(strings.NewReader(source), "")
	if err != nil {
		t.Fatal(err)
	}
	doc.ThemeOverride = ble.Theme{"mode": "Console"}
	original, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := ble.Parse(bytes.NewReader(original), "")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reopened.Bytes(); !bytes.Equal(original, got) {
		t.Fatal("metadata changed after save/reopen")
	}
	clone := doc.Clone()
	clone.DesignSystem().Title = "Other"
	clone.DesignSystem().Tokens["space.md"] = ble.TokenMetadata{Description: "Changed"}
	clone.DesignSystem().TextStyles["body"].Properties["fontSize"] = "$other"
	clone.DesignSystem().Components["button"] = ble.ComponentMetadata{Description: "Changed"}
	clone.ThemeOverride["mode"] = "Cabinet"
	if got, _ := doc.Bytes(); !bytes.Equal(original, got) || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("cloning shared mutable metadata or session theme")
	}
	w := ble.NewWorkspace(doc)
	if err := w.EditSimple("Edit overview", func(d *ble.Document) { d.DesignSystem().Overview = "New overview" }); err != nil {
		t.Fatal(err)
	}
	if !w.Undo() || doc.DesignSystem().Overview != "Neutral artwork" || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("undo lost metadata or session theme")
	}
	if !w.Redo() || doc.DesignSystem().Overview != "New overview" || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("redo lost metadata or session theme")
	}
	ordinary, _ := ble.NewDocument().Bytes()
	if bytes.Contains(ordinary, []byte("blueline")) {
		t.Fatal("ordinary documents acquired extension metadata")
	}
	if _, err := ble.Parse(strings.NewReader(strings.Replace(source, `"schemaVersion":1`, `"schemaVersion":2`, 1)), ""); err == nil {
		t.Fatal("unsupported metadata schema was silently accepted")
	}
}

func TestAttachDesignSystemDependenciesUndoRedoAndAliases(t *testing.T) {
	dir := t.TempDir()
	first := writeSystemFixture(t, dir, "Brand")
	other := t.TempDir()
	second := writeSystemFixture(t, other, "Brand")
	doc := ble.NewDocument()
	doc.SetDir(dir)
	doc.Imports = map[string]string{"Brand": first}
	if err := doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	doc.ThemeOverride = ble.Theme{"mode": "Console"}
	w := ble.NewWorkspace(doc)
	if err := w.AttachDesignSystem(first); err != nil {
		t.Fatal(err)
	}
	if len(doc.Imports) != 1 || doc.Blueline.DesignSystemAlias != "Brand" || filepath.IsAbs(doc.Imports["Brand"]) {
		t.Fatalf("existing absolute import was not reused as a relative attachment: %v", doc.Imports)
	}
	if err := w.AttachDesignSystem(second); err != nil {
		t.Fatal(err)
	}
	if doc.Blueline.DesignSystemAlias != "Brand-2" || doc.Library("Brand-2") == nil || doc.Find("Brand-2:button") == nil {
		t.Fatal("attachment did not load the new system immediately or overwrote an existing alias")
	}
	if !w.Undo() || doc.Blueline.DesignSystemAlias != "Brand" || doc.Library("Brand-2") != nil || doc.Library("Brand") == nil {
		t.Fatal("undo retained dependencies from the replaced attachment")
	}
	if !w.Redo() || doc.Blueline.DesignSystemAlias != "Brand-2" || doc.Library("Brand-2") == nil || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("redo did not restore dependencies and the session theme")
	}
	if _, err := w.Instantiate("Brand-2:button", nil, 0, 0); err != nil {
		t.Fatalf("newly attached component cannot be used: %v", err)
	}
	data, _ := doc.Bytes()
	if _, err := ble.Parse(bytes.NewReader(data), dir); err != nil {
		t.Fatalf("attached design cannot reopen: %v", err)
	}
	if err := w.Edit("Redirect dependency", func(d *ble.Document) error {
		d.Imports["Brand"] = second
		return d.ReloadLibraries()
	}); err != nil {
		t.Fatal(err)
	}
	if !w.Undo() || ble.CanonicalDocumentPath(doc.Library("Brand").Dir()) != ble.CanonicalDocumentPath(dir) {
		t.Fatal("undo reused a same-alias cache from a different import path")
	}
}

func TestDesignSystemAttachmentAndReloadFailuresKeepState(t *testing.T) {
	dir := t.TempDir()
	path := writeSystemFixture(t, dir, "Brand")
	doc := ble.NewDocument()
	doc.SetDir(dir)
	w := ble.NewWorkspace(doc)
	if err := w.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	before, _ := doc.Bytes()
	label := w.UndoLabel()
	for name, content := range map[string]string{
		"ordinary.ble": `{"version":"1","children":[]}`,
		"broken.ble":   `{"version":"1","blueline":{"schemaVersion":1,"designSystem":{"title":"Broken"}},"imports":{"missing":"missing.ble"},"children":[]}`,
	} {
		bad := filepath.Join(dir, name)
		if err := os.WriteFile(bad, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := w.AttachDesignSystem(bad); err == nil {
			t.Fatalf("invalid system %s attached", name)
		}
		if after, _ := doc.Bytes(); !bytes.Equal(before, after) || label != w.UndoLabel() {
			t.Fatal("failed attachment changed document or history")
		}
	}
	loaded := doc.Library("Brand")
	unmarked, _ := ble.NewDocument().Bytes()
	if err := os.WriteFile(path, unmarked, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doc.ReloadLibraries(); err == nil || doc.Library("Brand") != loaded {
		t.Fatal("reload accepted a source that is no longer a design system")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := doc.ReloadLibraries(); err == nil || doc.Library("Brand") != loaded {
		t.Fatal("failed reload discarded the last loaded system")
	}
	if after, _ := doc.Bytes(); !bytes.Equal(before, after) || label != w.UndoLabel() {
		t.Fatal("reload modified consumer data or history")
	}
	if err := ble.NewWorkspace(ble.NewDocument()).AttachDesignSystem(path); err == nil || !strings.Contains(err.Error(), "save") {
		t.Fatal("unsaved consumer accepted an unstable relative import")
	}
}

func TestDesignSystemCanvasHistoryKeepsLastLoadedSource(t *testing.T) {
	dir := t.TempDir()
	path := writeSystemFixture(t, dir, "Brand")
	doc := ble.NewDocument()
	doc.SetDir(dir)
	w := ble.NewWorkspace(doc)
	if err := w.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	instance, err := w.Instantiate("Brand:button", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.EditSimple("Move instance", func(_ *ble.Document) { instance.Set("x", 20) }); err != nil {
		t.Fatal(err)
	}
	lastLoaded := doc.Library("Brand")
	changed, _ := ble.NewDesignSystem("Brand").Bytes()
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doc.ReloadLibraries(); err == nil {
		t.Fatal("reload accepted a source that removed the instantiated component")
	}
	if !w.Undo() || doc.Library("Brand") != lastLoaded || doc.FindLocal(instance.ID).NumOr("x", -1) != 0 {
		t.Fatal("canvas undo discarded its last successfully loaded source")
	}
	if !w.Redo() || doc.Library("Brand") != lastLoaded || doc.FindLocal(instance.ID).NumOr("x", -1) != 20 {
		t.Fatal("canvas redo replaced its source with the invalid disk version")
	}
}

func TestDesignSystemRejectedAttachmentKeepsLoadedDependencies(t *testing.T) {
	dir := t.TempDir()
	oldPath := writeSystemFixture(t, dir, "Old")
	newPath := writeSystemFixture(t, dir, "New")
	doc := ble.NewDocument()
	doc.SetDir(dir)
	w := ble.NewWorkspace(doc)
	if err := w.AttachDesignSystem(oldPath); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Instantiate("Old:button", nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	before, _ := doc.Bytes()
	loaded, undo := doc.Library("Old"), w.UndoLabel()
	if err := os.Remove(oldPath); err != nil {
		t.Fatal(err)
	}
	if err := w.AttachDesignSystem(newPath); err == nil {
		t.Fatal("attachment accepted an unavailable dependency")
	}
	if after, _ := doc.Bytes(); !bytes.Equal(before, after) || doc.Library("Old") != loaded || w.UndoLabel() != undo {
		t.Fatal("rejected attachment changed consumer data, dependencies or undo history")
	}
}

func TestDesignSystemInvalidatedHistoryLeavesCurrentStateIntact(t *testing.T) {
	for _, direction := range []string{"Undo", "Redo"} {
		t.Run(direction, func(t *testing.T) {
			dir := t.TempDir()
			path := writeSystemFixture(t, dir, "Brand")
			doc := ble.NewDocument()
			doc.SetDir(dir)
			s := newCanvas(doc)
			w := s.WS
			if err := w.AttachDesignSystem(path); err != nil {
				t.Fatal(err)
			}
			instance, err := w.Instantiate("Brand:button", nil, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if direction == "Undo" {
				if err := w.Delete(instance); err != nil {
					t.Fatal(err)
				}
			} else if !w.Undo() {
				t.Fatal("could not prepare redo step")
			}
			updated, _ := ble.NewDesignSystem("New source without Button").Bytes()
			if err := os.WriteFile(path, updated, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := doc.ReloadLibraries(); err != nil {
				t.Fatal(err)
			}
			doc.ThemeOverride = ble.Theme{"mode": "Console"}
			w.Dirty = false
			s.InvalidateLayout()
			before, _ := doc.Bytes()
			loaded := doc.Library("Brand")
			undo, redo := w.HistoryLabels()
			changes := 0
			w.OnChange = func() { changes++ }
			a := &editorApp{cv: s}
			tt := newTester(a.view, 1440, 900)
			if err := tt.Click(direction); err != nil {
				t.Fatal(err)
			}
			operation := w.Undo
			if direction == "Redo" {
				operation = w.Redo
			}
			if operation() {
				t.Fatal("invalid history step reported success")
			}
			if after, _ := doc.Bytes(); !bytes.Equal(before, after) || w.Dirty || changes != 0 || doc.Library("Brand") != loaded || doc.ThemeOverride["mode"] != "Console" {
				t.Fatal("rejected history step changed current data, dependencies, dirty state or theme")
			}
			undoAfter, redoAfter := w.HistoryLabels()
			if len(undoAfter) != len(undo) || len(redoAfter) != len(redo) || w.UndoLabel() != undo[len(undo)-1] {
				t.Fatal("rejected history step changed the undo/redo stacks")
			}
			if !slices.Equal(undoAfter, undo) {
				t.Fatal("undo stack was replaced")
			}
			if !slices.Equal(redoAfter, redo) {
				t.Fatal("redo stack was replaced")
			}
			if !strings.Contains(s.Status, "Cannot "+strings.ToLower(direction)) || !strings.Contains(s.Status, "Brand:button") || !tt.HasText(s.Status) {
				t.Fatalf("history failure is not visible with component context: %q, %v", s.Status, tt.Texts())
			}
			if doc.Find("Brand:button") != nil || doc.Library("Brand").DesignSystem().Title != "New source without Button" {
				t.Fatal("history failure resurrected the older library")
			}
		})
	}
}

func TestProjectSystemCreationDiscoveryImportAndInitialMode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	first, err := projects.CreateProjectDesignSystem(p, "Brand", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := projects.CreateProjectDesignSystem(p, "Brand", nil)
	if err != nil || filepath.Base(first) != "Brand.lib.ble" || filepath.Base(second) != "Brand 2.lib.ble" {
		t.Fatalf("collision-safe system filenames: %s, %s, %v", first, second, err)
	}
	if _, err := projects.CreateProjectDesignSystem(p, " ", nil); err == nil {
		t.Fatal("empty system title accepted")
	}
	system := writeSystemFixture(t, filepath.Join(root, ".blueline"), "Romlin")
	consumer, err := projects.CreateNamedDesignUsingSystem(p, "Untitled", system, ble.Theme{"mode": "Console"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(consumer)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(f, "")
	_ = f.Close()
	if err != nil || doc.Blueline.DesignSystemAlias != "Romlin" || doc.DefaultTheme()["mode"] != "Console" || doc.Library("Romlin") == nil {
		t.Fatalf("new design did not persist its system and chosen mode: %+v %v", doc, err)
	}
	if _, err := projects.CreateNamedDesignUsingSystem(p, "Untitled", system, ble.Theme{"mode": "Missing"}); err == nil {
		t.Fatal("invalid initial mode accepted")
	}
	ordinary := filepath.Join(root, ".blueline", "ordinary.lib.ble")
	if err := os.WriteFile(ordinary, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	designs, err := projects.DiscoverDesigns(p)
	if err != nil {
		t.Fatal(err)
	}
	systems := 0
	for _, design := range designs {
		if design.Err != nil {
			t.Fatal(design.Err)
		}
		if design.System {
			systems++
		}
		if design.Path == ordinary && design.System {
			t.Fatal("unmarked library classified as a design system")
		}
	}
	if systems != 3 {
		t.Fatalf("discovered %d systems, want 3", systems)
	}
	imported, err := projects.ImportDesign(p, system)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := ble.ReadDesignSystem(imported); err != nil || d.DesignSystem().Title != "Romlin" {
		t.Fatalf("projects.Project import discarded system metadata: %v", err)
	}
}

func TestDesignSystemNativeEntryPoints(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	beforePreferences := appPrefs
	t.Cleanup(func() { appPrefs = beforePreferences })
	appPrefs.Appearance = "light"
	root := ble.CanonicalDocumentPath(t.TempDir()) // projects register canonical paths
	ps, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	path := writeSystemFixture(t, filepath.Join(root, ".blueline"), "Romlin")
	designs, err := projects.DiscoverDesigns(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps}
	w := &editorWindow{dash: d, home: true, shown: func() documentHandle { return nil }}
	w.openSpace(root, "Example")
	tt := newTester(w.view, 1100, 900)
	chooseContextItem(t, tt, "Project Example", "New design system…")
	if !d.systemDialog.open || !tt.HasText("System name") {
		t.Fatal("the project's menu in the sidebar did not open the system creation form")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)

	tab := &editorApp{cv: newCanvas(ble.NewDocument()), doc: &harnessDocument{}, nav: editorNavigation{
		projects: ps, projectsLoaded: true, current: &ps[0], designs: designs,
	}}
	panel := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { tab.projectPanel() })
	}, 320, 700)
	if !panel.HasText("Design systems") || !panel.HasText(filepath.Base(path)) {
		t.Fatalf("system not discoverable in the Project tab: %v", panel.Texts())
	}
	saveSystemUIArtifact(t, panel, "system-project-tab.png")

	tab.systemDialog = newDesignUsingSystemDialog(ps[0], path)
	dialog := newTester(func() {
		applyAppearance()
		tab.systemDialog.view(func() {})
	}, 1100, 900)
	if tab.systemDialog.source != path || !dialog.HasText("Initial mode") || !dialog.HasText("Cabinet") {
		t.Fatalf("new design must present an explicit starting mode: %v", dialog.Texts())
	}
	if err := dialog.Click("Cabinet"); err != nil {
		t.Fatal(err)
	}
	if err := dialog.Click("Console"); err != nil {
		t.Fatal(err)
	}
	if !dialog.HasText("Console") {
		t.Fatal("chosen initial mode not displayed")
	}
	saveSystemUIArtifact(t, dialog, "system-dialog.png")
	appPrefs.Appearance = "dark"
	dialog.Resize(980, 680)
	if !dialog.HasText("Console") || !dialog.HasText("Create design") || !dialog.HasText("Cancel") {
		t.Fatal("mode dialog lost its actions in a constrained dark window")
	}
	saveSystemUIArtifact(t, dialog, "system-dialog-dark-small.png")

	doc := ble.NewDocument()
	doc.SetDir(filepath.Dir(path))
	a := &editorApp{cv: newCanvas(doc)}
	a.useDesignSystem(systemChoice{path: path})
	assets := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(8)).Children(func() { a.assets() })
	}, 320, 700)
	if err := assets.Click("Design system actions"); err != nil {
		t.Fatal(err)
	}
	if !assets.HasText("Romlin") || !assets.HasText("Open Romlin") || !assets.HasText("Reload system") || a.systemError != "" {
		t.Fatalf("attachment actions missing: %v, %s", assets.Texts(), a.systemError)
	}
	before, _ := doc.Bytes()
	if err := os.WriteFile(path, []byte(`broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := assets.Click("Reload system"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.cv.LibraryError, "last loaded") || !assets.HasText(a.cv.LibraryError) || doc.Library("Romlin") == nil {
		t.Fatalf("reload failure has no retained-version feedback: %v", assets.Texts())
	}
	if after, _ := doc.Bytes(); !bytes.Equal(before, after) {
		t.Fatal("native reload replaced consumer data")
	}
	saveSystemUIArtifact(t, assets, "system-assets-reload-error.png")
}

func saveSystemUIArtifact(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("BLUELINE_UI_ARTIFACT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:gosec // G703: artifact dir comes from the test's own env var
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name)) //nolint:gosec // G703: artifact file under the test's env dir
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNewDesignSystemCanStartFromAStarterLook(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := projects.Register(nil, "Example", ble.CanonicalDocumentPath(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	d := newSystemDocumentDialog(ps[0])
	tt := newTester(func() { d.view(func() {}) }, 1100, 900)
	if !tt.HasText("Start from") || !tt.HasText("Add tokens, text styles and components yourself.") {
		t.Fatalf("no choice of where to start: %v", tt.Texts())
	}
	if err := tt.Click("Start from Kanton"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(100 * time.Millisecond)
	saveSystemUIArtifact(t, tt, "system-start-from.png")
	if d.look != "Kanton" || d.title != "Kanton" || !tt.HasText("For information-heavy products that must read as calm and exact.") {
		t.Fatalf("look %q, title %q: %v", d.look, d.title, tt.Texts())
	}
	d.title = "Atelier"
	if err := tt.Click("Start from Switchboard"); err != nil || d.title != "Atelier" {
		t.Fatalf("choosing a look replaced a typed name: %q, %v", d.title, err)
	}
}
