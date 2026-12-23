package editor

import (
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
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
func homeTester(t *testing.T, d *dashboard) *ui.Tester {
	t.Helper()
	w := testWindow(&editorWindow{dash: d, home: true, shown: func() documentHandle { return nil }})
	return newTester(w.view, 1440, 900)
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
	d := testDashboard(&dashboard{})
	for i := range 23 {
		d.projects = append(d.projects, projects.Project{Name: fmt.Sprintf("project %02d", i), Path: fmt.Sprintf("/code/p%02d", i), Opened: now.Add(-time.Duration(i) * time.Hour)})
	}
	tt := homeTester(t, d)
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

// The status is one thing, the most pressing first, and a folder that is not
// set up or gone does not count as open.
func TestHomeStatusShowsTheMostPressingThing(t *testing.T) {
	idle := func() *workspace { return &workspace{} }
	running := idle()
	running.agent.running = true
	edited := &workspace{editors: []*editorApp{{doc: &harnessDocument{state: mygo.DocumentState{Edited: true}}}}}
	for _, tc := range []struct {
		name  string
		space *workspace
		read  homeRead
		want  homeStatus
	}{
		{"agent over updates", running, homeRead{updates: 2}, homeStatus{kind: homeRunning}},
		{"unsaved over missing", edited, homeRead{missing: true}, homeStatus{kind: homeUnsaved}},
		{"open over updates", idle(), homeRead{updates: 2}, homeStatus{kind: homeOpen}},
		{"updates", nil, homeRead{updates: 2}, homeStatus{homeUpdates, 2}},
		{"not set up in the sidebar", idle(), homeRead{bare: true}, homeStatus{kind: homeBare}},
		{"gone while in the sidebar", idle(), homeRead{missing: true}, homeStatus{kind: homeMissing}},
		{"nothing to say", nil, homeRead{}, homeStatus{}},
	} {
		if got := homeStatusOf(tc.space, tc.read); got != tc.want {
			t.Errorf("%s: status %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Rows read the branch and the state of the folder from disk, for the page
// shown only.
func TestHomeReadsTheProjectsOnThePage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, bare := filepath.Join(root, "repo"), filepath.Join(root, "bare")
	for _, dir := range []string{filepath.Join(repo, ".blueline"), filepath.Join(repo, ".git"), bare} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/feat/table\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	d := testDashboard(&dashboard{projects: []projects.Project{
		{Name: "repo", Path: repo, Opened: now},
		{Name: "bare", Path: bare, Opened: now},
		{Name: "gone", Path: filepath.Join(root, "gone"), Opened: now},
	}})
	for i := range homePageSize {
		d.projects = append(d.projects, projects.Project{Name: fmt.Sprintf("old %d", i), Path: filepath.Join(root, strconv.Itoa(i))})
	}
	tt := homeTester(t, d)
	waitFrames(t, tt, func() bool {
		return tt.HasText("feat/table") && tt.HasText("Not set up") && tt.HasText("Folder not found")
	})
	if len(d.reads) != homePageSize {
		t.Fatalf("read %d projects, want the %d on the page", len(d.reads), homePageSize)
	}
}

func TestAddingAFolderListsItWithoutSettingItUp(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Now()
	d := testDashboard(&dashboard{projects: []projects.Project{{Name: "older", Path: "/code/older", Opened: now.Add(-time.Hour)}}})
	if err := projects.Save(d.projects); err != nil {
		t.Fatal(err)
	}
	w := testWindow(&editorWindow{dash: d, home: true, shown: func() documentHandle { return nil }})
	root := filepath.Join(t.TempDir(), "site")
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := w.addFolder(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(projects.DesignDir(root)); !os.IsNotExist(err) {
		t.Fatalf("adding the folder set it up: %v", err)
	}
	if !w.home || len(w.spaces) != 1 || w.spaces[0].name != "site" {
		t.Fatalf("not opened in the sidebar from Home: home %v, spaces %v", w.home, w.spaces)
	}
	if first := recentProjects(d.projects)[0]; first.Name != "site" {
		t.Fatalf("top of the list is %q, want the folder added", first.Name)
	}
	w.switchToIndex(0)
	if _, err := os.Stat(projects.DesignDir(root)); !d.reinitOpen || !os.IsNotExist(err) {
		t.Fatalf("switching to the folder set it up unasked: asked %v, %v", d.reinitOpen, err)
	}
}

func TestHomeFirstRun(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	tt := homeTester(t, testDashboard(&dashboard{}))
	for _, text := range []string{"Open a folder to start designing. Projects you open appear here.", "No projects yet", "Add project"} {
		if !tt.HasText(text) {
			t.Errorf("first run is missing %q: %v", text, tt.Texts())
		}
	}
	if tt.HasText("Recent") || tt.HasText("Libraries") {
		t.Fatalf("first run lists sections: %v", tt.Texts())
	}
}

func TestHomeSearchNarrowsTheProjects(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := testDashboard(&dashboard{projects: []projects.Project{{Name: "Alpha", Path: "/code/alpha"}, {Name: "Beta", Path: "/code/beta"}}})
	tt := homeTester(t, d)
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("bet")
	settle(tt)
	if tt.HasText("Alpha") || !tt.HasText("Beta") || !tt.HasText("1 of 2 projects matches") {
		t.Fatalf("search did not narrow the list: %v", tt.Texts())
	}
	d.search = "zzz"
	settle(tt)
	if !tt.HasText("No projects match “zzz”") {
		t.Fatalf("empty search not explained: %v", tt.Texts())
	}
	if err := tt.Click("Clear search"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if d.search != "" || !tt.HasText("Alpha") {
		t.Fatalf("search not cleared: %q %v", d.search, tt.Texts())
	}
}

func TestHomeOffersToSetUpAFolderWithoutDesigns(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	d := testDashboard(&dashboard{projects: []projects.Project{{Name: "Bare", Path: root}}})
	tt := homeTester(t, d)
	waitFrames(t, tt, func() bool { return tt.HasText("Not set up") })
	if err := tt.Click("Bare"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !d.reinitOpen || !tt.HasText("Set up") {
		t.Fatalf("no offer to set up: %v", tt.Texts())
	}
}

func TestHomeProjectSettingsRenameAndRemove(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := projects.Register(nil, "Original", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := projects.Initialize(ps[0]); err != nil {
		t.Fatal(err)
	}
	design := filepath.Join(root, ".blueline", "work.ble")
	if err := os.WriteFile(design, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d := testDashboard(&dashboard{projects: ps})
	tt := homeTester(t, d)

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

	chooseContextItem(t, tt, "Renamed", "Remove from Home")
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

func TestLastOpened(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	for elapsed, want := range map[time.Duration]string{
		10 * time.Second:     "Now",
		3 * time.Hour:        "3h ago",
		20 * time.Hour:       "20h ago",
		30 * time.Hour:       "Yesterday",
		48 * time.Hour:       "2 days ago",
		14 * 24 * time.Hour:  "Nov 28",
		400 * 24 * time.Hour: "Nov 7, 2025",
	} {
		if got := lastOpened(now.Add(-elapsed), now); got != want {
			t.Errorf("lastOpened(%v) = %q, want %q", elapsed, got, want)
		}
	}
	if got := lastOpened(time.Time{}, now); got != "" {
		t.Errorf("lastOpened(never) = %q, want none", got)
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
