package editor

import (
	"blueline/internal/ble"
	"blueline/internal/poll"
	"blueline/internal/projects"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// paletteOutline is the results as they read: headings, then names.
func paletteOutline(results paletteResults) []string {
	out := []string{}
	for _, r := range results.rows {
		switch r.kind {
		case paletteHeading:
			out = append(out, "# "+r.title)
		case paletteProjectRow:
			out = append(out, r.project.project.Name)
		case paletteFileRow:
			out = append(out, r.file.name)
		}
	}
	return out
}

func TestPaletteSearchRanksAndScopes(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 11, n, 0, 0, 0, 0, time.UTC) }
	project := func(name string, position int, opened int) paletteProject {
		return paletteProject{project: projects.Project{Name: name, Path: "/work/" + name, Opened: day(opened)}, position: position, current: name == "bustle"}
	}
	all := []paletteProject{
		project("blueprint", 0, 20),
		project("bustle", 2, 2),
		project("blueline", 1, 1),
		project("sky blue", 0, 25),
	}
	file := func(project, folder, name string, modified int) paletteFile {
		return paletteFile{project: project, folder: folder, name: name, path: project + "/" + folder + "/" + name, modified: day(modified)}
	}
	files := []paletteFile{
		file("blueprint", "guides", "Onboarding", 28),
		file("bustle", "mobile", "Bluetooth", 3),
		file("bustle", "web", "True blue", 27),
		file("bustle", "web", "Bluesky", 9),
		file("bustle", "", "Checkout", 4),
	}

	for _, tc := range []struct {
		query  string
		scope  paletteScope
		want   []string
		counts [paletteScopes]int
	}{
		{"", paletteAll, []string{"# Open projects", "blueline", "bustle", "# Recent files", "Onboarding", "True blue", "Bluesky", "Checkout"}, [paletteScopes]int{6, 2, 4}},
		// Names starting with the query, then holding it, then found only by
		// their project or folder; open projects before others as good.
		{" BLUE ", paletteAll, []string{"# Projects", "blueline", "blueprint", "sky blue", "# Files", "Bluesky", "Bluetooth", "True blue", "Onboarding"}, [paletteScopes]int{7, 3, 4}},
		{"blue", paletteFiles, []string{"Bluesky", "Bluetooth", "True blue", "Onboarding"}, [paletteScopes]int{7, 3, 4}},
		{"mobile", paletteProjects, []string{}, [paletteScopes]int{1, 0, 1}},
		{"pricng", paletteAll, []string{}, [paletteScopes]int{}},
	} {
		got := searchPalette(all, files, tc.query, tc.scope)
		if !slices.Equal(paletteOutline(got), tc.want) || got.counts != tc.counts {
			t.Errorf("%q in scope %d: %q %v, want %q %v", tc.query, tc.scope, paletteOutline(got), got.counts, tc.want, tc.counts)
		}
	}

	// Enter opens the current project until something is typed, then the best
	// match, unless the arrows chose a row that is still listed.
	empty := searchPalette(all, files, "", paletteAll).rows
	if got := paletteSelection(empty, ""); got != "project:/work/bustle" {
		t.Errorf("before typing, chose %q", got)
	}
	found := searchPalette(all, files, "blue", paletteAll).rows
	if got := paletteSelection(found, "project:/work/gone"); got != "project:/work/blueline" {
		t.Errorf("after typing, chose %q", got)
	}
	if got := paletteSelection(found, "project:/work/blueprint"); got != "project:/work/blueprint" {
		t.Errorf("lost the arrows' choice: %q", got)
	}
}

func TestSplitMatchCountsRunes(t *testing.T) {
	before, match, after := splitMatch("Éditeur Détails", "dét")
	if before != "Éditeur " || match != "Dét" || after != "ails" {
		t.Fatalf("split %q %q %q", before, match, after)
	}
	// İ is two bytes and lowers to one, so counting bytes in the lowered text
	// would cut in the wrong place.
	before, match, after = splitMatch("İİx", "x")
	if before != "İİ" || match != "x" || after != "" {
		t.Fatalf("split %q %q %q", before, match, after)
	}
	// İ lowers to i, so a search for i lists İzmir and highlights its İ.
	if !matchesQuery("İzmir", "i") {
		t.Fatal("İzmir does not match i")
	}
	before, match, after = splitMatch("İzmir", "i")
	if before != "" || match != "İ" || after != "zmir" {
		t.Fatalf("split %q %q %q", before, match, after)
	}
}

func TestEditedAgo(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	for elapsed, want := range map[time.Duration]string{
		12 * time.Minute:     "12 min ago",
		23 * time.Hour:       "23h ago",
		30 * time.Hour:       "yesterday",
		9 * 24 * time.Hour:   "Dec 3",
		400 * 24 * time.Hour: "Nov 7, 2025",
	} {
		if got := editedAgo(now.Add(-elapsed), now); got != want {
			t.Errorf("editedAgo(%v) = %q, want %q", elapsed, got, want)
		}
	}
}

// waitFrames draws frames until done holds, for what arrives from off the main
// thread.
func waitFrames(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := poll.Until(ctx, 2*time.Millisecond, func() bool {
		tt.Frame()
		return done()
	}); err != nil {
		t.Fatalf("still waiting: %v", tt.Texts())
	}
}

func TestPaletteOpensFindsEveryProjectAndSwitches(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w := testWindow(&editorWindow{dash: &dashboard{}, home: true})
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	s := scannedSpace(t, w, "Cart.ble", "mobile/Run detail.ble")
	// A project that is not in the sidebar, and one whose folder is gone.
	closed := t.TempDir()
	if err := os.MkdirAll(filepath.Join(closed, ".blueline", "web"), 0o750); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(closed, ".blueline", "web", "Runs.ble")
	if err := os.WriteFile(runs, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The newer of the two, so listed first.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(runs, later, later); err != nil {
		t.Fatal(err)
	}
	if err := projects.Save([]projects.Project{
		{Name: "shop", Path: s.key},
		{Name: "docs", Path: closed},
		{Name: "gone", Path: filepath.Join(closed, "nowhere")},
	}); err != nil {
		t.Fatal(err)
	}
	doc := &stubDocument{state: mygo.DocumentState{Name: "Run detail.ble", Path: filepath.Join(s.key, ".blueline", "mobile", "Run detail.ble")}}
	doc.onSelect = func() { shown = doc }
	app := &editorApp{doc: doc, space: s, cv: newCanvas(ble.NewDocument())}
	app.cv.InvalidateLayout()
	s.editors = []*editorApp{app}
	tt := newTester(w.view, 1440, 900)

	tt.Key(ui.Cmd, ui.KeyK)
	waitFrames(t, tt, func() bool { return tt.Focused("Search projects and files") && w.palette.reading == 0 })
	tt.Type("run")
	for _, text := range []string{"Runs", "All", "2"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %v", text, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	if w.palette.scope != paletteFiles || !tt.Focused("Search projects and files") {
		t.Fatalf("Tab twice: scope %d", w.palette.scope)
	}
	// Down from Runs, which is listed first, to the open Run detail.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if w.palette.open || w.editor() != s.editors[0] || len(s.editors) != 1 {
		t.Fatalf("Enter on an open file: open %v, showing %v of %d", w.palette.open, w.editor(), len(s.editors))
	}

	// A click leaves the keyboard in the field.
	tt.Key(ui.Cmd, ui.KeyK)
	waitFrames(t, tt, func() bool { return w.palette.reading == 0 })
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Type("gone")
	if !tt.Focused("Search projects and files") || w.palette.scope != paletteProjects {
		t.Fatalf("after clicking a scope: scope %d, query %q", w.palette.scope, w.palette.query)
	}
	if !tt.HasText("Folder not found") {
		t.Fatalf("a project without its folder: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.palette.open || tt.HasText("tab to switch") {
		t.Fatalf("Escape left it open: %v", tt.Texts())
	}
}

// editorWindowTester shows a window with one design open in its editor.
func editorWindowTester(t *testing.T) (*editorWindow, *ui.Tester) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, _ := newChromeTester(t, 1440, 900)
	doc := &stubDocument{state: mygo.DocumentState{Name: "Sketch.ble"}}
	w := testWindow(&editorWindow{shown: func() documentHandle { return doc }})
	a.doc, a.space = doc, w.openSpace("", "")
	a.space.editors = []*editorApp{a}
	return w, newTester(w.view, 1440, 900)
}

func TestPaletteEscapeReturnsFocusToTheCanvas(t *testing.T) {
	w, tt := editorWindowTester(t)
	if err := tt.Click("Design canvas"); err != nil {
		t.Fatal(err)
	}

	tt.Key(ui.Cmd, ui.KeyK)
	waitFrames(t, tt, func() bool { return tt.Focused("Search projects and files") })
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.palette.open || !tt.Focused("Design canvas") {
		t.Fatalf("after Escape: open %v, canvas focused %v", w.palette.open, tt.Focused("Design canvas"))
	}
}
