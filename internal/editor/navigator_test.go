package editor

import (
	"blueline/internal/projects"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// scannedSpace is a project in w with the given design files, as last read.
func scannedSpace(t *testing.T, w *editorWindow, files ...string) *workspace {
	t.Helper()
	root := t.TempDir()
	for _, file := range files {
		path := filepath.Join(root, ".blueline", filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := w.openSpace(root, "shop")
	s.scan = scanProject(root)
	if s.scan.err != nil {
		t.Fatal(s.scan.err)
	}
	return s
}

// rowOutline is the rows as the tree reads: kind, depth and name.
func rowOutline(rows []navRow) []string {
	kinds := map[navKind]string{navProject: "project", navSystem: "system", navFolder: "folder", navDesign: "design", navNote: "note", navGap: "gap"}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		line := kinds[r.kind] + " " + strconv.Itoa(r.depth) + " " + r.name
		if r.kind == navFolder {
			line += " (" + strconv.Itoa(r.count) + ")"
		}
		if r.app != nil {
			line += " open"
		}
		out = append(out, line)
	}
	return out
}

func TestNavigatorRowsMirrorTheProjectFolder(t *testing.T) {
	w := testWindow(&editorWindow{})
	s := scannedSpace(t, w, "Zebra.ble", "mobile/Home.ble", "mobile/flows/Pay.ble", "web/Board.ble")
	if _, err := projects.CreateProjectDesignSystem(projects.Project{Path: s.key}, "Brand", nil); err != nil {
		t.Fatal(err)
	}
	s.scan = scanProject(s.key)
	// A design the app has just made is not in the last reading.
	draft := filepath.Join(s.key, ".blueline", "mobile", "New.ble")
	s.editors = []*editorApp{
		{space: s, doc: &stubDocument{state: mygo.DocumentState{Name: "Zebra.ble", Path: filepath.Join(s.key, ".blueline", "Zebra.ble")}}},
		{space: s, doc: &stubDocument{state: mygo.DocumentState{Name: "New.ble", Path: draft}}},
	}
	opened := map[string]bool{}
	expanded := func(key string, byDefault bool) bool {
		if open, ok := opened[key]; ok {
			return open
		}
		return byDefault
	}

	want := []string{"project 0 shop", "system 1 Brand", "folder 1 mobile (3)", "folder 1 web (1)", "design 1 Zebra open", "gap 0 "}
	if got := rowOutline(navigatorRows(w.spaces, expanded, "")); !slices.Equal(got, want) {
		t.Fatalf("folded folders:\n%q\nwant\n%q", got, want)
	}

	for _, key := range s.revealKeys(s.editors[1]) {
		opened[key] = true
	}
	want = []string{"project 0 shop", "system 1 Brand", "folder 1 mobile (3)", "folder 2 flows (1)", "design 2 Home", "design 2 New open", "folder 1 web (1)", "design 1 Zebra open", "gap 0 "}
	if got := rowOutline(navigatorRows(w.spaces, expanded, "")); !slices.Equal(got, want) {
		t.Fatalf("revealing a design:\n%q\nwant\n%q", got, want)
	}

	opened[s.key] = false
	if got := rowOutline(navigatorRows(w.spaces, expanded, "")); !slices.Equal(got, []string{"project 0 shop"}) {
		t.Fatalf("a folded project shows %q", got)
	}
}

func TestSidebarSelectsAnOpenDesignAndClosesALooseOne(t *testing.T) {
	w := testWindow(&editorWindow{})
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	s := scannedSpace(t, w, "Cart.ble", "Checkout.ble")
	for _, name := range []string{"Cart.ble", "Checkout.ble"} {
		doc := &stubDocument{state: mygo.DocumentState{Name: name, Path: filepath.Join(s.key, ".blueline", name)}}
		doc.onSelect = func() { s.last, shown = doc, doc }
		s.editors = append(s.editors, &editorApp{doc: doc, space: s})
	}
	loose := w.openSpace("", "")
	doc := &closingDocument{state: mygo.DocumentState{Name: "Sketch.ble", Path: "/tmp/Sketch.ble"}}
	app := &editorApp{doc: doc, space: loose}
	doc.close = func() { loose.remove(app) }
	loose.editors = []*editorApp{app}
	shown, w.home = s.editors[0].doc, true
	tt := newTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(w.navigator)
	}, 400, 600)

	if err := tt.Click("Checkout"); err != nil {
		t.Fatal(err)
	}
	if w.editor() != s.editors[1] || len(s.editors) != 2 {
		t.Fatalf("choosing an open design showed %v with %d open", w.editor(), len(s.editors))
	}

	// A design outside every project has no project row to show its agent.
	loose.unseenReply = true
	settle(tt)
	if _, ok := tt.Find("Agent replied"); !ok {
		t.Fatal("the loose design does not show its agent's reply")
	}

	chooseContextItem(t, tt, "Sketch", "Close")
	if len(w.spaces) != 1 || tt.HasText("Sketch") {
		t.Fatalf("the design outside every project is still listed: %v", tt.Texts())
	}
}

func TestSidebarCollapsesAndComesBack(t *testing.T) {
	w := testWindow(&editorWindow{dash: &dashboard{}, shown: func() documentHandle { return nil }, home: true})
	tt := newTester(w.view, 1440, 900)
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Sidebar"); ok {
		t.Fatal("the sidebar is still shown")
	}
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Sidebar"); !ok {
		t.Fatal("the sidebar did not come back")
	}
}

func TestCollapsedSidebarRailSwitchesProjects(t *testing.T) {
	w := testWindow(&editorWindow{dash: &dashboard{}})
	w.sh.prefs.NavigatorCollapsed = true
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, name := range []string{"shop", "docs"} {
		root := t.TempDir()
		s := w.openSpace(root, name)
		doc := &stubDocument{state: mygo.DocumentState{Name: "Home.ble", Path: filepath.Join(root, ".blueline", "Home.ble")}}
		doc.onSelect = func() { s.last, shown = doc, doc }
		s.editors = []*editorApp{{doc: doc, space: s}}
		s.last = doc
	}
	shop, docs := w.spaces[0], w.spaces[1]
	shown, w.home = shop.last, true
	tt := newTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(w.navigatorRail)
	}, 400, 600)
	marked := func() []string {
		var out []string
		for _, label := range []string{"Home", "Project shop", "Project docs"} {
			if tt.Checked(label) {
				out = append(out, label)
			}
		}
		return out
	}

	if got := marked(); !slices.Equal(got, []string{"Home"}) {
		t.Fatalf("on Home the rail marks %q", got)
	}
	docs.unseenReply = true
	settle(tt)
	dot, ok := tt.Find("Agent replied")
	tile, _ := tt.Find("Project docs")
	if !ok || dot.Y > tile.Y+tile.H/2 || dot.Y+dot.H < tile.Y-dot.H {
		t.Fatalf("the reply's dot is at %+v, its project's tile at %+v", dot, tile)
	}

	click(t, tt, "Project docs")
	if w.editor() != docs.editors[0] {
		t.Fatal("the tile did not show its project")
	}
	if got := marked(); !slices.Equal(got, []string{"Project docs"}) {
		t.Fatalf("the rail marks %q", got)
	}
	if _, ok := tt.Find("Agent replied"); ok {
		t.Fatal("the reply is still marked unseen")
	}

	click(t, tt, "Project shop")
	if w.editor() != shop.editors[0] {
		t.Fatal("the tile did not switch project")
	}
	click(t, tt, "Home")
	if w.editor() != nil {
		t.Fatal("Home is not shown")
	}
}

func TestEditorBesideSidebarFitsTheMinimumWindow(t *testing.T) {
	for _, tc := range []struct {
		name      string
		collapsed bool
		toggle    string
	}{
		{name: "sidebar", toggle: "Hide sidebar"},
		{name: "rail", collapsed: true, toggle: "Show sidebar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newChromeTester(t, 960, 620)
			doc := &stubDocument{state: mygo.DocumentState{Name: "Sketch.ble"}}
			w := testWindow(&editorWindow{shown: func() documentHandle { return doc }})
			w.sh.prefs.NavigatorCollapsed = tc.collapsed
			a.cv.sh = w.sh
			a.doc, a.space = doc, w.openSpace("", "")
			a.space.editors = []*editorApp{a}
			tt := newTester(w.view, 960, 620)
			for _, label := range []string{tc.toggle, "Resize inspector", "Toggle inspector", "Design canvas"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s is missing", label)
				}
				if r.X < 0 || r.W <= 0 || r.X+r.W > 960 {
					t.Errorf("%s is outside the minimum window: %+v", label, r)
				}
			}
			if r, _ := tt.Find("Resize inspector"); r.X > 960-inspectorSize.min+panelHandleWidth {
				t.Errorf("the inspector is narrower than its least or cut off: handle at %v", r.X)
			}
		})
	}
}

func TestDeletingAClosedDesignNeedsItsProjectFree(t *testing.T) {
	s := scannedSpace(t, testWindow(&editorWindow{}), "Cart.ble")
	path := filepath.Join(s.key, ".blueline", "Cart.ble")
	release, err := lockProject(s.key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.window.sh.deleteDesignFile(path); err == nil {
		t.Error("deleted a design of a project another session holds")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	release()
	if err := s.window.sh.deleteDesignFile(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the design is still there: %v", err)
	}
}
