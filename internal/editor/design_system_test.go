package editor

import (
	"bytes"
	"image/png"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func writeSystemFixture(t *testing.T, dir, name string) string {
	t.Helper()
	d := mqt.NewDesignSystem(name)
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.AddChild(nil, &mqt.Node{ID: "button", Type: "frame", Props: map[string]any{"reusable": true, "width": 120, "height": 40}})
	path := filepath.Join(dir, name+".lib.mqt")
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDesignSystemMetadataRoundtripCloneAndUndo(t *testing.T) {
	source := `{"version":"1","maquette":{"schemaVersion":1,"designSystem":{"title":"Romlin","overview":"Neutral artwork","tokens":{"space.md":{"group":"Spacing","description":"Default gap","dtcgType":"dimension","unit":"px","renamedTo":"space.medium"}},"textStyles":{"body":{"group":"Text","description":"Body copy","properties":{"fontSize":"$type.body.size"}}},"components":{"button":{"group":"Actions","description":"Main action"}}}},"children":[]}`
	doc, err := mqt.Parse(strings.NewReader(source), "")
	if err != nil {
		t.Fatal(err)
	}
	doc.ThemeOverride = mqt.Theme{"mode": "Console"}
	original, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := mqt.Parse(bytes.NewReader(original), "")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reopened.Bytes(); !bytes.Equal(original, got) {
		t.Fatal("metadata changed after save/reopen")
	}
	clone := doc.Clone()
	clone.DesignSystem().Title = "Other"
	clone.DesignSystem().Tokens["space.md"] = mqt.TokenMetadata{Description: "Changed"}
	clone.DesignSystem().TextStyles["body"].Properties["fontSize"] = "$other"
	clone.DesignSystem().Components["button"] = mqt.ComponentMetadata{Description: "Changed"}
	clone.ThemeOverride["mode"] = "Cabinet"
	if got, _ := doc.Bytes(); !bytes.Equal(original, got) || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("cloning shared mutable metadata or session theme")
	}
	w := mqt.NewWorkspace(doc)
	if err := w.EditSimple("Edit overview", func(d *mqt.Document) { d.DesignSystem().Overview = "New overview" }); err != nil {
		t.Fatal(err)
	}
	if !w.Undo() || doc.DesignSystem().Overview != "Neutral artwork" || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("undo lost metadata or session theme")
	}
	if !w.Redo() || doc.DesignSystem().Overview != "New overview" || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("redo lost metadata or session theme")
	}
	ordinary, _ := mqt.NewDocument().Bytes()
	if bytes.Contains(ordinary, []byte("maquette")) {
		t.Fatal("ordinary documents acquired extension metadata")
	}
	if _, err := mqt.Parse(strings.NewReader(strings.Replace(source, `"schemaVersion":1`, `"schemaVersion":2`, 1)), ""); err == nil {
		t.Fatal("unsupported metadata schema was silently accepted")
	}
}

func TestAttachDesignSystemDependenciesUndoRedoAndAliases(t *testing.T) {
	dir := t.TempDir()
	first := writeSystemFixture(t, dir, "Brand")
	other := t.TempDir()
	second := writeSystemFixture(t, other, "Brand")
	doc := mqt.NewDocument()
	doc.SetDir(dir)
	doc.Imports = map[string]string{"Brand": first}
	if err := doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	doc.ThemeOverride = mqt.Theme{"mode": "Console"}
	w := mqt.NewWorkspace(doc)
	if err := w.AttachDesignSystem(first); err != nil {
		t.Fatal(err)
	}
	if len(doc.Imports) != 1 || doc.Maquette.DesignSystemAlias != "Brand" || filepath.IsAbs(doc.Imports["Brand"]) {
		t.Fatalf("existing absolute import was not reused as a relative attachment: %v", doc.Imports)
	}
	if err := w.AttachDesignSystem(second); err != nil {
		t.Fatal(err)
	}
	if doc.Maquette.DesignSystemAlias != "Brand-2" || doc.Library("Brand-2") == nil || doc.Find("Brand-2:button") == nil {
		t.Fatal("attachment did not load the new system immediately or overwrote an existing alias")
	}
	if !w.Undo() || doc.Maquette.DesignSystemAlias != "Brand" || doc.Library("Brand-2") != nil || doc.Library("Brand") == nil {
		t.Fatal("undo retained dependencies from the replaced attachment")
	}
	if !w.Redo() || doc.Maquette.DesignSystemAlias != "Brand-2" || doc.Library("Brand-2") == nil || doc.ThemeOverride["mode"] != "Console" {
		t.Fatal("redo did not restore dependencies and the session theme")
	}
	if _, err := w.Instantiate("Brand-2:button", nil, 0, 0); err != nil {
		t.Fatalf("newly attached component cannot be used: %v", err)
	}
	data, _ := doc.Bytes()
	if _, err := mqt.Parse(bytes.NewReader(data), dir); err != nil {
		t.Fatalf("attached design cannot reopen: %v", err)
	}
	if err := w.Edit("Redirect dependency", func(d *mqt.Document) error {
		d.Imports["Brand"] = second
		return d.ReloadLibraries()
	}); err != nil {
		t.Fatal(err)
	}
	if !w.Undo() || mqt.CanonicalDocumentPath(doc.Library("Brand").Dir()) != mqt.CanonicalDocumentPath(dir) {
		t.Fatal("undo reused a same-alias cache from a different import path")
	}
}

func TestDesignSystemAttachmentAndReloadFailuresKeepState(t *testing.T) {
	dir := t.TempDir()
	path := writeSystemFixture(t, dir, "Brand")
	doc := mqt.NewDocument()
	doc.SetDir(dir)
	w := mqt.NewWorkspace(doc)
	if err := w.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	before, _ := doc.Bytes()
	label := w.UndoLabel()
	for name, content := range map[string]string{
		"ordinary.mqt": `{"version":"1","children":[]}`,
		"broken.mqt":   `{"version":"1","maquette":{"schemaVersion":1,"designSystem":{"title":"Broken"}},"imports":{"missing":"missing.mqt"},"children":[]}`,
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
	unmarked, _ := mqt.NewDocument().Bytes()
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
	if err := mqt.NewWorkspace(mqt.NewDocument()).AttachDesignSystem(path); err == nil || !strings.Contains(err.Error(), "save") {
		t.Fatal("unsaved consumer accepted an unstable relative import")
	}
}

func TestDesignSystemCanvasHistoryKeepsLastLoadedSource(t *testing.T) {
	dir := t.TempDir()
	path := writeSystemFixture(t, dir, "Brand")
	doc := mqt.NewDocument()
	doc.SetDir(dir)
	w := mqt.NewWorkspace(doc)
	if err := w.AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	instance, err := w.Instantiate("Brand:button", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.EditSimple("Move instance", func(d *mqt.Document) { instance.Set("x", 20) }); err != nil {
		t.Fatal(err)
	}
	lastLoaded := doc.Library("Brand")
	changed, _ := mqt.NewDesignSystem("Brand").Bytes()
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
	doc := mqt.NewDocument()
	doc.SetDir(dir)
	w := mqt.NewWorkspace(doc)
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
			doc := mqt.NewDocument()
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
			updated, _ := mqt.NewDesignSystem("New source without Button").Bytes()
			if err := os.WriteFile(path, updated, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := doc.ReloadLibraries(); err != nil {
				t.Fatal(err)
			}
			doc.ThemeOverride = mqt.Theme{"mode": "Console"}
			w.Dirty = false
			s.InvalidateLayout()
			before, _ := doc.Bytes()
			loaded := doc.Library("Brand")
			undo, redo := w.HistoryLabels()
			changes := 0
			w.OnChange = func() { changes++ }
			a := &editorApp{cv: s}
			tt := ui.NewTester(func(c *ui.Context) {
				applyAppearance(c)
				ui.Column(c).Fill().Children(func() { a.toolbar(c); a.statusbar(c) })
			}, 1440, 180)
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
	first, err := projects.CreateProjectDesignSystem(p, "Brand")
	if err != nil {
		t.Fatal(err)
	}
	second, err := projects.CreateProjectDesignSystem(p, "Brand")
	if err != nil || filepath.Base(first) != "Brand.lib.mqt" || filepath.Base(second) != "Brand 2.lib.mqt" {
		t.Fatalf("collision-safe system filenames: %s, %s, %v", first, second, err)
	}
	if _, err := projects.CreateProjectDesignSystem(p, " "); err == nil {
		t.Fatal("empty system title accepted")
	}
	system := writeSystemFixture(t, filepath.Join(root, ".maquette"), "Romlin")
	consumer, err := projects.CreateNamedDesignUsingSystem(p, "Untitled", system, mqt.Theme{"mode": "Console"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(consumer)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := mqt.Parse(f, "")
	f.Close()
	if err != nil || doc.Maquette.DesignSystemAlias != "Romlin" || doc.DefaultTheme()["mode"] != "Console" || doc.Library("Romlin") == nil {
		t.Fatalf("new design did not persist its system and chosen mode: %+v %v", doc, err)
	}
	if _, err := projects.CreateNamedDesignUsingSystem(p, "Untitled", system, mqt.Theme{"mode": "Missing"}); err == nil {
		t.Fatal("invalid initial mode accepted")
	}
	ordinary := filepath.Join(root, ".maquette", "ordinary.lib.mqt")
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
	if d, err := mqt.ReadDesignSystem(imported); err != nil || d.DesignSystem().Title != "Romlin" {
		t.Fatalf("projects.Project import discarded system metadata: %v", err)
	}
}

func TestDesignSystemNativeEntryPoints(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	beforePreferences := appPrefs
	t.Cleanup(func() { appPrefs = beforePreferences })
	appPrefs.Appearance = "light"
	root := mqt.CanonicalDocumentPath(t.TempDir()) // projects register canonical paths
	ps, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	path := writeSystemFixture(t, filepath.Join(root, ".maquette"), "Romlin")
	designs, err := projects.DiscoverDesigns(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: 0, designs: designs}
	tt := ui.NewTester(d.projectsView, 1100, 900)
	if !tt.HasText("Design systems") || !tt.HasText("Romlin") {
		t.Fatalf("system not discoverable in projects.Project view: %v", tt.Texts())
	}
	saveSystemUIArtifact(t, tt, "system-projects.Project.png")
	if err := tt.Click("New design system"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !d.systemDialog.open || !tt.HasText("System name") {
		t.Fatal("projects.Project action did not open the system creation form")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("New design using this system"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if d.systemDialog.source != path || !tt.HasText("Initial mode") || !tt.HasText("Cabinet") {
		t.Fatalf("new design must present an explicit starting mode: %v", tt.Texts())
	}
	if err := tt.Click("Cabinet"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Console"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Console") {
		t.Fatal("chosen initial mode not displayed")
	}
	saveSystemUIArtifact(t, tt, "system-projects.Project-dialog.png")
	appPrefs.Appearance = "dark"
	tt.SetSize(980, 680)
	if !tt.HasText("Console") || !tt.HasText("Create design") || !tt.HasText("Cancel") {
		t.Fatal("mode dialog lost its actions in a constrained dark window")
	}
	saveSystemUIArtifact(t, tt, "system-projects.Project-dialog-dark-small.png")

	doc := mqt.NewDocument()
	doc.SetDir(filepath.Dir(path))
	a := &editorApp{cv: newCanvas(doc)}
	a.attachDesignSystem(path)
	assets := ui.NewTester(func(c *ui.Context) {
		applyAppearance(c)
		ui.Column(c).Fill().Padding(16).Gap(8).Children(func() { a.assets(c) })
	}, 320, 700)
	if !assets.HasText("Romlin") || !assets.HasText("Open system") || !assets.HasText("Reload system") || a.systemError != "" {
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
	if dir := os.Getenv("MAQUETTE_UI_ARTIFACT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
