package editor

import (
	"blueline/internal/ble"
	"blueline/internal/poll"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

func TestClickingANotificationShowsItsProjectsAgent(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble"}, "b": {"b1.ble"}}, "a", "b")
	sent := fakeNotifications(w.sh, true)
	a, b := w.spaces[0], w.spaces[1]
	raised := 0
	w.sh.window = w
	w.sh.desktop.raise = func(*editorWindow) { raised++ }

	b.agent.running = true
	b.editors[0].finishAgent(context.Background(), b.agent.conversation(), "", "Done", nil)
	b.editors[0].sidebarTab, b.editors[0].cv.showLayers = "Layers", false
	id := (*sent)[0].id

	for _, home := range []bool{false, true} {
		w.switchTo(a)
		w.home = home
		w.sh.openNotification(id)
		if w.home || w.active() != b {
			t.Fatalf("from home=%v the click did not show project b", home)
		}
		if b.editors[0].leftTab() != "Agent" || !b.editors[0].cv.showLayers {
			t.Fatalf("from home=%v the agent panel is hidden: tab %q", home, b.editors[0].leftTab())
		}
	}
	if raised != 2 {
		t.Fatalf("the window was raised %d times, want 2", raised)
	}

	// A project that can no longer be opened only brings the window forward.
	w.switchTo(a)
	w.sh.openNotification(projectNotification + "/code/gone")
	if raised != 3 || w.active() != a || len(w.spaces) != 2 {
		t.Fatalf("raised=%d shown=%q projects=%d", raised, w.active().name, len(w.spaces))
	}
}

// changedProject is a window on Cart, the first of its project's designs, all
// of them open, and an agent turn that changes the designs it is given.
func changedProject(t *testing.T) (*editorWindow, *workspace, func(context.Context, ...string)) {
	t.Helper()
	h := newTestHost(nil)
	w := testWindow(&editorWindow{dash: testDashboard(&dashboard{})})
	w.sh.tools = h
	fakeNotifications(w.sh, false)
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	files := []string{"Cart.ble", "Checkout.ble", "mobile/Profile.ble"}
	s := scannedSpace(t, w, files...)
	project := projects.Project{Name: s.name, Path: s.key}
	path := func(file string) string { return filepath.Join(s.key, ".blueline", filepath.FromSlash(file)) }
	for _, file := range files {
		design := session.New(ble.NewDocument())
		h.RegisterSession("", path(file), design)
		doc := &stubDocument{state: mygo.DocumentState{Name: filepath.Base(file), Path: path(file)}}
		doc.onSelect = func() { s.last, shown, w.home = doc, doc, false }
		s.editors = append(s.editors, &editorApp{doc: doc, space: s, cv: canvasOn(w.sh, design)})
	}
	s.editors[0].doc.Select()
	conversation := s.agent.conversation()
	turn := func(ctx context.Context, changed ...string) {
		t.Helper()
		token, _, err := h.StartTurn(context.WithoutCancel(ctx), toolhost.TurnStart{Project: &project, Design: path(files[0]), Request: "tidy"})
		if err != nil {
			t.Fatal(err)
		}
		s.agent.running, s.agent.turnID = true, token
		for _, file := range changed {
			input := `{"filePath":` + strconv.Quote(path(file)) + `,"input":"doc.create('frame',{width:100,height:200})"}`
			if _, err := h.Serve(token, "", "", "execute", json.RawMessage(input)); err != nil {
				t.Fatal(err)
			}
		}
		s.editors[0].finishAgent(ctx, conversation, token, "Done", nil)
	}
	return w, s, turn
}

// wantDot fails unless the sidebar shows the dot of an agent's change on row,
// "" for no row, and marks designs designs.
func wantDot(t *testing.T, tt *ui.Tester, s *workspace, when, row string, designs int) {
	t.Helper()
	settle(tt)
	got := ""
	if dot, ok := tt.Find("Changed by agent"); ok {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && dot.Y >= a.Bounds.Y && dot.Y < a.Bounds.Y+a.Bounds.H && dot.X < a.Bounds.X+a.Bounds.W {
				got = a.Name
				break
			}
		}
	}
	if got != row || len(s.unseenChanges) != designs {
		t.Fatalf("%s: dot on row %q with %d designs marked, want %q with %d", when, got, len(s.unseenChanges), row, designs)
	}
}

func TestDesignAnAgentChangedIsDottedUntilViewed(t *testing.T) {
	w, s, turn := changedProject(t)
	tt := newTester(w.view, 1440, 900)

	turn(t.Context(), "Cart.ble", "Checkout.ble")
	wantDot(t, tt, s, "after a turn with Cart in view", "Checkout", 1)
	click(t, tt, "Checkout")
	wantDot(t, tt, s, "after viewing Checkout", "", 0)

	turn(t.Context(), "mobile/Profile.ble")
	wantDot(t, tt, s, "changed in a folded folder", "Folder mobile", 1)
	click(t, tt, "Folder mobile")
	wantDot(t, tt, s, "with the folder open", "Profile", 1)
	click(t, tt, "Folder mobile")
	wantDot(t, tt, s, "with the folder folded again", "Folder mobile", 1)
	click(t, tt, "Folder mobile")
	click(t, tt, "Profile")
	wantDot(t, tt, s, "after viewing Profile", "", 0)
}

// A turn the person stops keeps its edits, so what it changed is still marked.
func TestStoppedTurnDotsTheDesignsItChanged(t *testing.T) {
	w, s, turn := changedProject(t)
	tt := newTester(w.view, 1440, 900)
	stopped, stop := context.WithCancel(t.Context())
	stop()

	turn(stopped, "Checkout.ble")

	wantDot(t, tt, s, "after a stopped turn", "Checkout", 1)
}

func TestDesignChangedWhileAwayKeepsItsDotUntilTheWindowIsFocused(t *testing.T) {
	w, s, turn := changedProject(t)
	tt := newTester(w.view, 1440, 900)
	away := true
	w.sh.desktop.inBackground = func() bool { return away }
	w.sh.window = w

	turn(t.Context(), "Cart.ble")
	wantDot(t, tt, s, "changed while the app is in the background", "Cart", 1)
	// The agent can show a design while the person is elsewhere.
	s.editors[1].doc.Select()
	settle(tt)
	s.editors[0].doc.Select()
	wantDot(t, tt, s, "shown again while still in the background", "Cart", 1)

	away = false
	w.sh.clearSeenReply()
	wantDot(t, tt, s, "after the window is focused", "", 0)
}

// Home stands in for the design, which the person is then not looking at.
func TestDesignChangedBehindHomeIsDottedUntilShown(t *testing.T) {
	w, s, turn := changedProject(t)
	tt := newTester(w.view, 1440, 900)
	w.showHome()
	settle(tt)

	turn(t.Context(), "Cart.ble")
	wantDot(t, tt, s, "changed behind Home", "Cart", 1)

	click(t, tt, "Cart")
	wantDot(t, tt, s, "after showing it", "", 0)
}

func TestRenamingAFolderKeepsTheDotsOfItsClosedDesigns(t *testing.T) {
	w, s, turn := changedProject(t)
	tt := newTester(w.view, 1440, 900)
	turn(t.Context(), "mobile/Profile.ble")
	s.editors = s.editors[:2] // Profile is closed without having been viewed.

	w.renameFolder(s, "mobile", "phone")
	s.scan = scanProject(s.key)

	wantDot(t, tt, s, "after renaming its folder", "Folder phone", 1)
}

// The sidebar renames a design through its document, which reports the new
// path later.
func TestRenamingAnOpenDesignKeepsItsDot(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no installed agents to look up
	path := filepath.Join(scannedSpace(t, testWindow(&editorWindow{}), "Cart.ble").key, ".blueline", "Cart.ble")
	sh := newShell()
	sh.tools = newTestHost(nil)
	sh.openDocuments()
	fakeNotifications(sh, true)
	if _, err := sh.docs.Open(path); err != nil {
		t.Fatal(err)
	}
	s := sh.window.spaces[0]
	t.Cleanup(func() {
		s.editors[0].doc.Close()
		sh.window.win.Close()
	})
	s.markUnseenChanges([]toolhost.Change{{Path: path}})

	renamed, err := sh.RenameDesign(path, filepath.Join(filepath.Dir(path), "Basket.ble"))
	if err != nil {
		t.Fatal(err)
	}

	moved := func() (ok bool) {
		mygo.RunOnMain(func() { ok = s.unseenChange(renamed) && len(s.unseenChanges) == 1 })
		return ok
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poll.Until(ctx, time.Millisecond, moved); err != nil {
		t.Fatal("the renamed design lost its mark")
	}
}
