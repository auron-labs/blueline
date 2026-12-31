//go:build harness

package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/auron-labs/mygo"
)

// The latest reply's changes are stepped through across designs: Keep leaves a
// screen as the turn made it and Revert puts it back, and the review ends once
// each is decided.
func TestReviewKeepsOrRevertsEachChangedScreen(t *testing.T) {
	project := projects.Project{Name: "P", Path: t.TempDir()}
	path := func(name string) string { return filepath.Join(project.Path, ".blueline", name+".ble") }
	sh := newShell()
	h := newTestHost(nil)
	sh.tools = h
	fakeNotifications(sh, false)
	w := testWindow(&editorWindow{sh: sh})
	w.shown = func() documentHandle { return nil }
	space := w.openSpace(project.Path, "P")
	space.agent.setProviders(sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	apps := make([]*editorApp, 0, 2)
	for _, name := range []string{"home", "profile"} {
		p := path(name)
		d := ble.NewDocument()
		d.AddChild(nil, ble.NewNode(name, "frame", map[string]any{"name": name + " screen", "width": 200., "height": 300., "fill": "#ffffff"}))
		s := session.New(d)
		h.RegisterSession("", p, s)
		doc := &stubDocument{state: mygo.DocumentState{Name: name + ".ble", Path: p}}
		app := &editorApp{space: space, doc: doc, cv: canvasOn(sh, s), nav: editorNavigation{current: &project, path: p}}
		space.editors = append(space.editors, app)
		apps = append(apps, app)
	}
	a := apps[0]
	loaded := make(chan func(), 1)
	a.syncAgentScope(func(show func()) { loaded <- show })
	(<-loaded)()
	conversation := space.agent.conversation()

	token, _, err := h.StartTurn(context.Background(), toolhost.TurnStart{Project: &project, Design: path("home"), Request: "tidy"})
	if err != nil {
		t.Fatal(err)
	}
	space.agent.running, space.agent.turnID = true, token
	for _, name := range []string{"home", "profile"} {
		input := `{"filePath":` + strconv.Quote(path(name)) + `,"input":"doc.set('` + name + `','fill','#000000')"}`
		if _, err := h.Serve(token, "", "", "execute", json.RawMessage(input)); err != nil {
			t.Fatal(err)
		}
	}
	a.finishAgent(context.Background(), conversation, token, "Done", nil)
	fill := func(i int, id string) string { return apps[i].cv.Doc.FindLocal(id).Str("fill") }

	panel := newTester(func() { a.agentView() }, 320, 900)
	if err := panel.Click("Review 2 changes"); err != nil {
		t.Fatal(err, panel.Texts())
	}
	first := newTester(func() { apps[0].canvas() }, 900, 700)
	if !first.HasText("home · home screen changed · 1 of 2") {
		t.Fatalf("review bar: %v", first.Texts())
	}
	if err := first.Click("Revert"); err != nil {
		t.Fatal(err)
	}
	if fill(0, "home") != "#ffffff" || fill(1, "profile") != "#000000" {
		t.Fatalf("after Revert: home %s, profile %s", fill(0, "home"), fill(1, "profile"))
	}
	if apps[0].cv.compare.active() {
		t.Fatal("the design left behind is still comparing")
	}

	second := newTester(func() { apps[1].canvas() }, 900, 700)
	if !second.HasText("profile · profile screen changed · 2 of 2") {
		t.Fatalf("review bar: %v", second.Texts())
	}
	if err := second.Click("Keep"); err != nil {
		t.Fatal(err)
	}
	if apps[1].cv.compare.active() || apps[1].cv.Status != "All changes reviewed" || fill(1, "profile") != "#000000" {
		t.Fatalf("after Keep: comparing %v, status %q, fill %s", apps[1].cv.compare.active(), apps[1].cv.Status, fill(1, "profile"))
	}

	// Going back shows what was decided, and undo returns a reverted screen to
	// being undecided.
	if err := panel.Click("Review 2 changes"); err != nil {
		t.Fatal(err)
	}
	a.showReview(conversation.review, 0)
	reviewing := apps[0].cv
	if !reviewing.reviewReverted() {
		t.Fatal("the reverted screen does not read as reverted")
	}
	reviewing.WS.Undo()
	if fill(0, "home") != "#000000" || reviewing.reviewReverted() {
		t.Fatalf("after undo: home %s", fill(0, "home"))
	}
}
