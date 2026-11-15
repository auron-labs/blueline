package editor

import (
	"blueline/internal/projects"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// chooseMenuItem opens the popover menu of the named button and picks item.
func chooseMenuItem(t *testing.T, tt *ui.Tester, button, item string) {
	t.Helper()
	if err := tt.Click(button); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
}

func TestProjectRegistrationViewDuplicateAndErrors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := projects.Register(nil, "Original", root)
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
	if err := os.Symlink("/proc/self", filepath.Join(unwritable, ".blueline")); err != nil {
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
	if !tt.HasText(filepath.Base(root) + "/.blueline/") {
		t.Fatalf("missing storage preview: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".blueline")); !os.IsNotExist(err) {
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
	loaded, err := projects.Load()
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
	ps, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".blueline", "work.ble")
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ps[0].LastDesign = "work.ble"
	if err := projects.Save(ps); err != nil {
		t.Fatal(err)
	}
	ps, err = projects.Load()
	if err != nil || ps[0].LastDesign != "work.ble" {
		t.Fatalf("resume metadata: %v %v", ps, err)
	}
	designs, err := projects.DiscoverDesigns(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: 0, designs: designs}
	tt := ui.NewTester(func(c *ui.Context) { d.projectsView(c) }, 980, 680)
	if !tt.HasText("Resume") || !tt.HasText("Designs") {
		t.Fatalf("resume or designs missing: %v", tt.Texts())
	}
	chooseMenuItem(t, tt, "Actions for Example", "Project settings")
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Remove from projects"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("removal touched design: %v", err)
	}
	ps, err = projects.Load()
	if err != nil || len(ps) != 0 {
		t.Fatalf("removal not persisted: %v %v", ps, err)
	}
}

func TestProjectSettingsRenameAndSelectionPersistence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := projects.Register(nil, "Original", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps, projectIndex: 0}
	tt := ui.NewTester(d.projectsView, 1440, 856)
	if !tt.HasText("Your project is ready") {
		t.Fatal(tt.Texts())
	}
	chooseMenuItem(t, tt, "Actions for Original", "Project settings")
	d.projectName = "Renamed"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	loaded, err := projects.Load()
	if err != nil || loaded[0].Name != "Renamed" {
		t.Fatalf("rename not persisted: %v %v", loaded, err)
	}
	d.selectProject(0)
	if got := projects.LoadSelected(loaded); got != 0 {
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
	if _, err := os.Stat(filepath.Join(ps[0].Path, ".blueline")); err != nil {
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
