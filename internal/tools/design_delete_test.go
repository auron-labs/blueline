package tools

import (
	"context"
	"encoding/json"
	"errors"
	"maquette/internal/agent"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type deleteFixture struct {
	h        *Host
	project  projects.Project
	design   string
	system   string
	versions map[string][]recordedVersion
	closed   []string
	asked    []agent.Permission
	answer   agent.Decision
}

func newDeleteFixture(t *testing.T) *deleteFixture {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	f := &deleteFixture{project: registered[0], h: newTestHost(nil)}
	f.system = writeSystemFixture(t, filepath.Join(root, ".maquette"), "Romlin")
	if f.design, err = projects.CreateNamedDesign(f.project, "Old"); err != nil {
		t.Fatal(err)
	}
	f.versions = recordVersions(f.h)
	testEnv(f.h).close = func(path string) { f.closed = append(f.closed, path) }
	testEnv(f.h).ask = func(p agent.Permission) (agent.Decision, error) {
		f.asked = append(f.asked, p)
		return f.answer, nil
	}
	return f
}

func (f *deleteFixture) deleteAs(clientID, path string) (any, error) {
	payload, _ := json.Marshal(map[string]string{"filePath": path})
	return f.h.callFrom(clientID, "delete_design", payload)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestDeleteDesignAsksFirst(t *testing.T) {
	f := newDeleteFixture(t)

	f.answer = agent.Deny
	if _, err := f.deleteAs("", f.design); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("a declined deletion returned %v", err)
	}
	if !exists(f.design) || len(f.versions[f.design]) != 0 || len(f.closed) != 0 {
		t.Fatalf("a declined deletion changed something: exists=%v versions=%v closed=%v", exists(f.design), f.versions, f.closed)
	}
	if len(f.asked) != 1 || f.asked[0] != (agent.Permission{Title: "Delete design", Kind: "delete", Detail: filepath.Base(f.design)}) {
		t.Fatalf("asked %+v", f.asked)
	}

	// Unsaved edits are part of the final version kept in history.
	s := session.New(mqt.NewDocument())
	s.Doc.AddChild(nil, &mqt.Node{ID: "unsaved", Type: "rectangle", Props: map[string]any{"width": 10., "height": 10.}})
	f.h.RegisterSession("", f.design, s)
	want, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	f.answer = agent.AllowOnce
	out, err := f.deleteAs("", f.design)
	if err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("allowed deletion: %v, %v", out, err)
	}
	if exists(f.design) {
		t.Fatal("the design is still on disk")
	}
	versions := f.versions[f.design]
	if len(versions) != 1 || versions[0].reason != history.BeforeDelete || string(versions[0].data) != string(want) {
		t.Fatalf("final version: %+v", versions)
	}
	if len(f.closed) != 1 || f.closed[0] != f.design {
		t.Fatalf("window closed for %v", f.closed)
	}
}

func TestDeleteDesignKeepsClosedDesignInHistory(t *testing.T) {
	f := newDeleteFixture(t)
	want, err := os.ReadFile(f.design)
	if err != nil {
		t.Fatal(err)
	}
	f.answer = agent.AllowOnce
	if _, err := f.deleteAs("", f.design); err != nil {
		t.Fatal(err)
	}
	if v := f.versions[f.design]; len(v) != 1 || string(v[0].data) != string(want) {
		t.Fatalf("closed design's final version: %+v", v)
	}
}

func TestDeleteDesignRejectsWithoutAsking(t *testing.T) {
	f := newDeleteFixture(t)
	f.answer = agent.AllowOnce
	other := filepath.Join(t.TempDir(), ".maquette", "other.mqt")
	for name, path := range map[string]string{
		"design system":  f.system,
		"missing design": filepath.Join(filepath.Dir(f.design), "gone.mqt"),
		"outside":        other,
		"relative":       "Old.mqt",
		"not a design":   filepath.Join(filepath.Dir(f.design), "notes.txt"),
	} {
		if _, err := f.deleteAs("", path); err == nil {
			t.Errorf("%s: deleted", name)
		}
	}
	if len(f.asked) != 0 || !exists(f.design) || !exists(f.system) {
		t.Fatalf("asked %v; design exists %v, system exists %v", f.asked, exists(f.design), exists(f.system))
	}
	if _, err := f.deleteAs("", f.system); err == nil || !strings.Contains(err.Error(), "design systems") {
		t.Fatalf("system error: %v", err)
	}
}

func TestDeleteDesignInAgentTurn(t *testing.T) {
	f := newDeleteFixture(t)
	token, err := f.h.beginTurn(&f.project, f.design)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.deleteAs(token, f.design); err == nil || !strings.Contains(err.Error(), "no window") {
		t.Fatalf("a turn without a panel to ask in: %v", err)
	}

	// The turn asks through its own panel, never through the external dialog.
	var asked []agent.Permission
	f.answer = agent.AllowOnce
	f.h.askInTurn(token, func(p agent.Permission) (agent.Decision, error) {
		asked = append(asked, p)
		return agent.Deny, nil
	})
	if _, err := f.deleteAs(token, f.design); err == nil || len(asked) != 1 || len(f.asked) != 0 || !exists(f.design) {
		t.Fatalf("declined in panel: err=%v panel=%v dialog=%v", err, asked, f.asked)
	}

	// A turn cannot reach designs outside its project.
	outside := filepath.Join(t.TempDir(), ".maquette", "other.mqt")
	if _, err := f.deleteAs(token, outside); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
		t.Fatalf("out of scope: %v", err)
	}

	f.h.askInTurn(token, func(agent.Permission) (agent.Decision, error) { return agent.AllowOnce, nil })
	if _, err := f.deleteAs(token, f.design); err != nil || exists(f.design) {
		t.Fatalf("allowed in panel: %v, exists=%v", err, exists(f.design))
	}

	f.h.EndTurn(token)
	if _, err := f.deleteAs(token, f.design); err == nil {
		t.Fatal("an ended turn deleted")
	}
}

func TestDeleteDesignEndsWithTheTurn(t *testing.T) {
	f := newDeleteFixture(t)
	token, err := f.h.beginTurn(&f.project, f.design)
	if err != nil {
		t.Fatal(err)
	}
	// Stopping the turn while the question is open answers it with an error.
	f.h.askInTurn(token, func(agent.Permission) (agent.Decision, error) { return agent.Deny, context.Canceled })
	if _, err := f.deleteAs(token, f.design); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	if !exists(f.design) {
		t.Fatal("deleted while stopped")
	}
}

func TestDeleteDesignNeedsSomewhereToAsk(t *testing.T) {
	f := newDeleteFixture(t)
	testEnv(f.h).ask = nil
	if _, err := f.deleteAs("", f.design); err == nil || !strings.Contains(err.Error(), "no window") || !exists(f.design) {
		t.Fatalf("headless host: %v", err)
	}
}

// delete_design waits for the user without holding the UI thread: other
// tools keep working while it is pending.
func TestDeleteDesignDoesNotHoldTheUIThread(t *testing.T) {
	f := newDeleteFixture(t)
	var ui sync.Mutex
	testEnv(f.h).dispatch = func(fn func()) { ui.Lock(); defer ui.Unlock(); fn() }
	asking, release := make(chan struct{}), make(chan struct{})
	testEnv(f.h).ask = func(agent.Permission) (agent.Decision, error) {
		close(asking)
		<-release
		return agent.AllowOnce, nil
	}
	sock := shortSockPath(t)
	ln, err := ServeSocket(f.h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil {
			t.Error(err)
		}
	})
	cs := connectMCP(t, sock)

	done := make(chan string, 1)
	go func() {
		res := callTool(t, cs, "delete_design", map[string]any{"filePath": f.design})
		done <- resultText(t, res)
	}()
	select {
	case <-asking:
	case <-time.After(5 * time.Second):
		t.Fatal("never asked")
	}
	state := make(chan string, 1)
	go func() { state <- resultText(t, callTool(t, cs, "get_app_state", nil)) }()
	select {
	case text := <-state:
		if !strings.Contains(text, "maquette") {
			t.Fatalf("get_app_state: %s", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pending question blocked other tools")
	}
	close(release)
	select {
	case text := <-done:
		if !strings.Contains(text, `"deleted":true`) {
			t.Fatalf("delete_design: %s", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete_design never finished")
	}
	if exists(f.design) {
		t.Fatal("design not deleted")
	}
}
