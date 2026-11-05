package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestProjectRegistryDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".pen")); !os.IsNotExist(err) {
		t.Fatal("preview mutated folder")
	}
	ps, i, err := registerProject(nil, "Example", root)
	if err != nil || i != 0 {
		t.Fatalf("register: %v %d", err, i)
	}
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	ps, i, err = registerProject(ps, "Other", link)
	if err != nil || i != 0 || len(ps) != 1 {
		t.Fatalf("duplicate: %v %d %v", err, i, ps)
	}
	loaded, err := loadProjects()
	if err != nil || len(loaded) != 1 || loaded[0].Name != "Example" {
		t.Fatalf("load: %v %v", loaded, err)
	}
	dir := filepath.Join(root, ".pen")
	if err := os.WriteFile(filepath.Join(dir, "valid.pen"), []byte(`{"version":"2.22","children":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.pen"), []byte(`invalid`), 0600); err != nil {
		t.Fatal(err)
	}
	designs, err := discoverDesigns(ps[0])
	if err != nil || len(designs) != 2 || designs[0].Err == nil || designs[1].Err != nil {
		t.Fatalf("discovery: %#v %v", designs, err)
	}
	if err := os.Remove(filepath.Join(dir, "bad.pen")); err != nil {
		t.Fatal(err)
	}
	designs, err = discoverDesigns(ps[0])
	if err != nil || len(designs) != 1 {
		t.Fatalf("refresh: %v %v", designs, err)
	}
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := discoverDesigns(ps[0]); err == nil {
		t.Fatal("missing project not reported")
	}
	ps, err = relinkProject(ps, 0, moved)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveProjects(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(moved, ".pen", "valid.pen")); err != nil {
		t.Fatal("removal touched files", err)
	}
	if _, _, err := registerProject(nil, "x", ""); err == nil {
		t.Fatal("empty location accepted")
	}
}

func TestProjectRegistrationViewDuplicateAndErrors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := registerProject(nil, "Original", root)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: -1, projectSearch: "hidden"}
	tt := ui.NewTester(func(c *ui.Context) { d.projectsView(c) }, 980, 680)
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	d.projectPath, d.projectName = alias, "Different name"
	tt.Frame()
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if d.adding || d.projectIndex != 0 || len(d.projects) != 1 || d.projectSearch != "" || !tt.HasText("Original") {
		t.Fatalf("duplicate not selected: %+v, %v", d, tt.Texts())
	}

	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	d.projectPath, d.projectName = filepath.Join(root, "missing"), "Invalid"
	tt.Frame()
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !d.adding || !strings.Contains(d.projectError, "project folder") || !tt.HasText(d.projectError) {
		t.Fatalf("invalid location not shown: %q %v", d.projectError, tt.Texts())
	}

	// procfs rejects creating regular files even when the test runs as root.
	if _, err := os.Stat("/proc/self"); err != nil {
		t.Skip("procfs unavailable for deterministic write failure")
	}
	unwritable := t.TempDir()
	if err := os.Symlink("/proc/self", filepath.Join(unwritable, ".pen")); err != nil {
		t.Fatal(err)
	}
	d.projectPath = unwritable
	tt.Frame()
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !d.adding || !strings.Contains(d.projectError, "not writable") || !tt.HasText(d.projectError) || len(d.projects) != 1 {
		t.Fatalf("write failure not shown: %q %v", d.projectError, tt.Texts())
	}
}

func TestProjectsHomeStatesAndCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	d := &dashboard{projectIndex: -1}
	tt := ui.NewTester(func(c *ui.Context) { d.projectsView(c) }, 980, 680)
	if !tt.HasText("No projects yet. Add a folder to get started.") {
		t.Fatalf("missing first-run state: %v", tt.Texts())
	}
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	d.projectPath, d.projectName = root, "Editable name"
	tt.Frame()
	if !tt.HasText(filepath.Base(root) + "/.pen/") {
		t.Fatalf("missing storage preview: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".pen")); !os.IsNotExist(err) {
		t.Fatalf("cancel modified project folder: %v", err)
	}
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	d.projectPath, d.projectName = root, "Example"
	tt.Frame()
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	loaded, err := loadProjects()
	if err != nil || len(loaded) != 1 || loaded[0].Name != "Example" || d.projectIndex != 0 {
		t.Fatalf("registration: %v %v", loaded, err)
	}
	d.selectProject(-1)
	d.projectSearch = "not found"
	tt.Frame()
	if !tt.HasText("No projects match your search.") || tt.HasText("Example") {
		t.Fatalf("incorrect search state: %v", tt.Texts())
	}
	d.projectSearch = "example"
	tt.Frame()
	if !tt.HasText("Example") || tt.HasText("No projects match your search.") {
		t.Fatalf("matching project not shown: %v", tt.Texts())
	}
}

func TestProjectsHomeResumeAndRemove(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := registerProject(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".pen", "work.pen")
	if err := os.WriteFile(path, []byte(`{"version":"2.22","children":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	ps[0].LastDesign = "work.pen"
	if err := saveProjects(ps); err != nil {
		t.Fatal(err)
	}
	ps, err = loadProjects()
	if err != nil || ps[0].LastDesign != "work.pen" {
		t.Fatalf("resume metadata: %v %v", ps, err)
	}
	designs, err := discoverDesigns(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: 0, designs: designs}
	tt := ui.NewTester(func(c *ui.Context) { d.projectsView(c) }, 980, 680)
	if !tt.HasText("Resume design") || !tt.HasText("Designs") {
		t.Fatalf("resume or count missing: %v", tt.Texts())
	}
	if err := tt.Click("Project settings"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Remove from projects"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("removal touched design: %v", err)
	}
	ps, err = loadProjects()
	if err != nil || len(ps) != 0 {
		t.Fatalf("removal not persisted: %v %v", ps, err)
	}
}

func TestProjectWatchRefreshesExternalChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0700); err != nil {
		t.Fatal(err)
	}
	selections := make(chan project, 1)
	stop := make(chan struct{})
	defer close(stop)
	updates := make(chan []projectDesign, 10)
	go watchProjectDesigns(selections, stop, 20*time.Millisecond, func(_ project, designs []projectDesign, err error) {
		if err == nil {
			select {
			case updates <- designs:
			default:
			}
		}
	})
	selections <- project{Path: root}
	select {
	case designs := <-updates:
		if len(designs) != 0 {
			t.Fatalf("initial designs: %v", designs)
		}
	case <-time.After(time.Second):
		t.Fatal("no initial discovery")
	}
	if err := os.WriteFile(filepath.Join(root, ".pen", "new.pen"), []byte(`{"version":"2.22","children":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(time.Second)
	for {
		select {
		case designs := <-updates:
			if len(designs) == 1 && designs[0].Err == nil {
				return
			}
		case <-timeout:
			t.Fatal("external change not discovered")
		}
	}
}

func TestProjectDiscoveryMetadataAndLocationErrors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := registerProject(nil, "Designs", root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".pen")
	fixture, err := os.ReadFile(filepath.Join("fixtures", "nested-frame.pen"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "valid.pen"), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unsupported.pen"), []byte(`{"version":"0.1","children":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	designs, err := discoverDesigns(ps[0])
	if err != nil || len(designs) != 2 {
		t.Fatalf("discovery: %#v, %v", designs, err)
	}
	if designs[0].Err == nil || designs[1].Err != nil || designs[1].Screens == 0 || designs[1].Modified.IsZero() {
		t.Fatalf("metadata: %#v", designs)
	}
	conflict := t.TempDir()
	if err := os.WriteFile(filepath.Join(conflict, ".pen"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := registerProject(ps, "conflict", conflict); err == nil {
		t.Fatal("accepted a file as the design directory")
	}
	if data, err := os.ReadFile(filepath.Join(conflict, ".pen")); err != nil || string(data) != "existing" {
		t.Fatalf("modified conflicting file: %q, %v", data, err)
	}
}

func TestProjectNewAndImportPreserveFilesAndDependencies(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := registerProject(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := createProjectDesign(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := createProjectDesign(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	if first == second || filepath.Base(second) != "Untitled 2.pen" {
		t.Fatalf("collision: %s %s", first, second)
	}
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "assets", "image.png"), []byte("image fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	lib := `{"version":"2.22","children":[{"id":"component","type":"frame","reusable":true,"width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"}}]}`
	if err := os.WriteFile(filepath.Join(source, "library.pen"), []byte(lib), 0600); err != nil {
		t.Fatal(err)
	}
	raw := `{"version":"2.22","imports":{"ui":"library.pen"},"children":[{"id":"screen","type":"frame","width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"},"children":[{"id":"ref","type":"ref","ref":"ui:component"}]}]}`
	sourcePath := filepath.Join(source, "Untitled.pen")
	if err := os.WriteFile(sourcePath, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	imported, err := importProjectDesign(ps[0], sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(imported) != "Untitled 3.pen" {
		t.Fatal(imported)
	}
	if err := rememberProjectDesign(imported); err != nil {
		t.Fatal(err)
	}
	saved, err := loadProjects()
	if err != nil || saved[0].LastDesign != filepath.Base(imported) {
		t.Fatalf("resume not remembered: %v %v", saved, err)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(f, filepath.Dir(imported))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.LibErrors()) != 0 {
		t.Fatalf("library copy: %v", doc.LibErrors())
	}
	fill := doc.Children[0].Props["fill"].(map[string]any)
	asset, err := doc.resolveURI(fill["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(asset)
	if err != nil || string(data) != "image fixture" {
		t.Fatalf("asset copy: %q %v", data, err)
	}
	for _, lib := range doc.libs {
		fill := lib.Children[0].Props["fill"].(map[string]any)
		asset, err := lib.resolveURI(fill["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(asset); err != nil {
			t.Fatalf("library asset: %v", err)
		}
	}
	unchanged, err := os.ReadFile(first)
	if err != nil || string(unchanged) != string(original) {
		t.Fatalf("existing file changed: %v", err)
	}
}

func TestProjectImportFailureCleansStaging(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := registerProject(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "bad.pen")
	if err := os.WriteFile(source, []byte(`{"version":"2.22","children":[{"id":"image","type":"rectangle","fill":{"type":"image","url":"missing.png"}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := importProjectDesign(ps[0], source); err == nil {
		t.Fatal("missing asset accepted")
	}
	entries, err := os.ReadDir(filepath.Join(ps[0].Path, ".pen"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial import left behind: %v %v", entries, err)
	}
	if err := os.WriteFile(source, []byte(`{"version":"2.22","imports":{"self":"bad.pen"},"children":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := importProjectDesign(ps[0], source); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("cyclic import: %v", err)
	}
}

func TestProjectSettingsRenameAndSelectionPersistence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := registerProject(nil, "Original", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: 0}
	tt := ui.NewTester(d.projectsView, 1440, 856)
	if !tt.HasText("Your project is ready") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Project settings"); err != nil {
		t.Fatal(err)
	}
	d.projectName = "Renamed"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadProjects()
	if err != nil || loaded[0].Name != "Renamed" {
		t.Fatalf("rename not persisted: %v %v", loaded, err)
	}
	d.selectProject(0)
	if got := loadSelectedProject(loaded); got != 0 {
		t.Fatalf("selected=%d", got)
	}
	d.designsLoading = false
	d.designsErr = os.ErrNotExist
	tt.Frame()
	if !tt.HasText("Project folder unavailable") || !tt.HasText("Locate folder") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Remove from projects"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ps[0].Path, ".pen")); err != nil {
		t.Fatal("remove touched files", err)
	}
}

func TestProjectAddDialogAtMinimumWindowSize(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := &dashboard{projectIndex: -1, adding: true, projectName: "Example", projectPath: "/unavailable/project"}
	tt := ui.NewTester(d.projectsView, 900, 620)
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	if d.projectError == "" || !tt.HasText(d.projectError) {
		t.Fatalf("error not shown: %v", tt.Texts())
	}
	bounds, ok := tt.Find("Cancel")
	if !ok || bounds.Y+bounds.H > 620 {
		t.Fatalf("cancel outside window: %v", bounds)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if d.adding {
		t.Fatal("cancel did not dismiss")
	}
}
