package editor

import (
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// chooseItem chooses an item of the menu showing: of the system's menu, or
// of the menu drawn in the window.
func chooseItem(tt *ui.Tester, item string) error {
	if tt.SystemMenu() != nil {
		return tt.ChooseMenuItem(item) //nolint:wrapcheck // test helper
	}
	return tt.Click(item) //nolint:wrapcheck // test helper
}

func chooseMenuItem(t *testing.T, tt *ui.Tester, button, item string) {
	t.Helper()
	if err := tt.Click(button); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := chooseItem(tt, item); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
}

// chooseContextItem right-clicks the element labelled target and chooses item
// from its menu.
func chooseContextItem(t *testing.T, tt *ui.Tester, target, item string) {
	t.Helper()
	if err := tt.RightClick(target); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := chooseItem(tt, item); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	tt.Advance(200 * time.Millisecond)
}

// homeTester shows Home for the registered projects, with nothing open.
func homeTester(t *testing.T, d *dashboard, width int) *ui.Tester {
	t.Helper()
	w := &editorWindow{dash: d, home: true, shown: func() documentHandle { return nil }}
	return newTester(w.view, float32(width), 900)
}

func TestHomeListsTheMostRecentlyOpenedFirst(t *testing.T) {
	now := time.Now()
	registered := []projects.Project{
		{Name: "old", Path: "/code/old", Opened: now.Add(-48 * time.Hour)},
		{Name: "never", Path: "/code/never"},
		{Name: "b", Path: "/code/b", Opened: now.Add(-time.Hour)},
		{Name: "recent", Path: "/code/recent", Opened: now.Add(-time.Minute)},
	}
	names := make([]string, 0, len(registered))
	for _, p := range recentProjects(registered) {
		names = append(names, p.Name)
	}
	if want := []string{"recent", "b", "old", "never"}; !slices.Equal(names, want) {
		t.Fatalf("Home order %v, want %v", names, want)
	}
}

func TestHomePagesThroughRecentProjects(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Now()
	d := &dashboard{}
	for i := range 23 {
		d.projects = append(d.projects, projects.Project{Name: fmt.Sprintf("project %02d", i), Path: fmt.Sprintf("/code/p%02d", i), Opened: now.Add(-time.Duration(i) * time.Hour)})
	}
	tt := homeTester(t, d, 1440)
	tt.Resize(1440, 1400)
	if !tt.HasText("project 00") || !tt.HasText("project 09") || tt.HasText("project 10") || !tt.HasText("1–10 of 23") {
		t.Fatalf("first page: %v", tt.Texts())
	}
	if err := tt.Click("Previous page"); err == nil && d.page != 0 {
		t.Fatal("Previous moved before the first page")
	}
	for range 2 {
		if err := tt.Click("Next page"); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("project 20") || !tt.HasText("project 22") || tt.HasText("project 19") || !tt.HasText("21–23 of 23") {
		t.Fatalf("last page: %v", tt.Texts())
	}
	// Removing projects keeps the page within the list.
	d.projects = d.projects[:5]
	settle(tt)
	if !tt.HasText("project 04") || tt.HasText("Next page") {
		t.Fatalf("after removal: %v", tt.Texts())
	}
}

func TestHomeRowsSayWhetherEachProjectIsOpen(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	view, cleanup, err := HarnessHome("")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	tt := newTester(view, 1440, 900)
	for _, text := range []string{
		"Projects", "Add project", "Recent", "7",
		"Open · 4 files", "Open · 2 files · agent running", "Open · 1 file · unsaved changes", "Open · 1 file",
		"Opened 2 days ago", "Opened 5 days ago", "Opened 2 weeks ago",
		"Libraries", "Starter UI (shadcn-style)",
	} {
		if !tt.HasText(text) {
			t.Errorf("Home is missing %q: %v", text, tt.Texts())
		}
	}
}

func TestHomeFirstRun(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	tt := homeTester(t, &dashboard{}, 1440)
	for _, text := range []string{"Open a folder to start designing. Projects you open appear here.", "No projects yet", "Add project"} {
		if !tt.HasText(text) {
			t.Errorf("first run is missing %q: %v", text, tt.Texts())
		}
	}
	if tt.HasText("Recent") || tt.HasText("Libraries") {
		t.Fatalf("first run lists sections: %v", tt.Texts())
	}
}

func TestHomeMarksAProjectWhoseFolderIsGone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := &dashboard{projects: []projects.Project{{Name: "Gone", Path: "/unavailable/gone"}}, unavailable: map[string]bool{"/unavailable/gone": true}}
	tt := homeTester(t, d, 1440)
	if !tt.HasText("Folder not found") {
		t.Fatalf("missing folder not marked: %v", tt.Texts())
	}
}

func TestHomeSearchNarrowsTheRecentList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := &dashboard{projects: []projects.Project{{Name: "Alpha", Path: "/code/alpha"}, {Name: "Beta", Path: "/code/beta"}}}
	tt := homeTester(t, d, 1440)
	d.search = "bet"
	settle(tt)
	if tt.HasText("Alpha") || !tt.HasText("Beta") {
		t.Fatalf("search did not narrow the list: %v", tt.Texts())
	}
	d.search = "zzz"
	settle(tt)
	if !tt.HasText("No projects match your search.") {
		t.Fatalf("empty search not explained: %v", tt.Texts())
	}
}

func TestHomeOffersToReinitializeAMissingDesignFolder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	project := projects.Project{Name: "Bare", Path: root}
	d := &dashboard{projects: []projects.Project{project}, uninitialized: map[string]bool{root: true}}
	tt := homeTester(t, d, 1440)
	if !tt.HasText("Not set up") {
		t.Fatalf("project without .blueline not marked: %v", tt.Texts())
	}
	if err := tt.Click("Bare"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !d.reinitOpen || !tt.HasText("Re-initialize") {
		t.Fatalf("no offer to re-initialize: %v", tt.Texts())
	}
}

func TestHomeProjectSettingsRenameAndRemove(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := projects.Register(nil, "Original", root)
	if err != nil {
		t.Fatal(err)
	}
	design := filepath.Join(root, ".blueline", "work.ble")
	if err := os.WriteFile(design, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{projects: ps}
	tt := homeTester(t, d, 1440)

	chooseContextItem(t, tt, "Original", "Project settings…")
	if !d.settings || !tt.HasText("Track implementation") {
		t.Fatalf("project settings did not open: %v", tt.Texts())
	}
	d.projectName = "Renamed"
	d.projectPrompt = "Design for iOS."
	settle(tt)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	loaded, err := projects.Load()
	if err != nil || len(loaded) != 1 || loaded[0].Name != "Renamed" || !tt.HasText("Renamed") {
		t.Fatalf("rename not persisted or shown: %v %v %v", loaded, err, tt.Texts())
	}

	promptFile := filepath.Join(root, ".blueline", "PROMPT.md")
	if data, err := os.ReadFile(promptFile); err != nil || strings.TrimSpace(string(data)) != "Design for iOS." {
		t.Fatalf("additional prompt not saved: %q %v", data, err)
	}
	chooseContextItem(t, tt, "Renamed", "Project settings…")
	if d.projectPrompt != "Design for iOS." {
		t.Fatalf("dialog did not load the saved prompt: %q", d.projectPrompt)
	}
	d.projectPrompt = " \n"
	settle(tt)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(promptFile); !os.IsNotExist(err) {
		t.Fatalf("clearing the prompt left its file: %v", err)
	}

	chooseContextItem(t, tt, "Renamed", "Remove from projects")
	if loaded, err := projects.Load(); err != nil || len(loaded) != 0 {
		t.Fatalf("removal not persisted: %v %v", loaded, err)
	}
	if _, err := os.Stat(design); err != nil {
		t.Fatalf("removing the project touched its designs: %v", err)
	}
	if !tt.HasText("No projects yet") {
		t.Fatalf("Home still lists the removed project: %v", tt.Texts())
	}
}

func TestOpenedAgo(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	for elapsed, want := range map[time.Duration]string{
		10 * time.Second:     "just now",
		time.Minute:          "1 minute ago",
		3 * time.Hour:        "3 hours ago",
		2 * 24 * time.Hour:   "2 days ago",
		7 * 24 * time.Hour:   "1 week ago",
		16 * 24 * time.Hour:  "2 weeks ago",
		200 * 24 * time.Hour: "on Apr 30, 2026",
	} {
		if got := openedAgo(now.Add(-elapsed), now); got != want {
			t.Errorf("openedAgo(%v) = %q, want %q", elapsed, got, want)
		}
	}
}
