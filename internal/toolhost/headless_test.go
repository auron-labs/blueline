package toolhost

import (
	"encoding/json"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// headlessFixture serves a headless host for a registered project; the
// per-user folders (project registry, history) are temporary.
func headlessFixture(t *testing.T) (call func(name string, args map[string]any) (map[string]any, string), root string, h *Host) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root = mqt.CanonicalDocumentPath(t.TempDir())
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	writeSystemFixture(t, filepath.Join(root, ".maquette"), "Romlin")
	h = NewHeadlessHost(&registered[0], RefuseToAsk)
	cs := connectMCP(t, h)
	call = func(name string, args map[string]any) (map[string]any, string) {
		t.Helper()
		res := callTool(t, cs, name, args)
		text := resultText(t, res)
		if res.IsError {
			return nil, text
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%s result %q: %v", name, text, err)
		}
		return out, ""
	}
	return call, root, h
}

func versionsOf(t *testing.T, path string) []history.Version {
	t.Helper()
	store, err := history.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	v, err := store.List(path)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestHeadlessSaveKeepsVersions(t *testing.T) {
	call, _, _ := headlessFixture(t)
	created, text := call("create_design", map[string]any{"name": "Login"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	if _, text := call("execute", map[string]any{"filePath": path, "input": "doc.create('rectangle',{width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	versions := versionsOf(t, path)
	if len(versions) == 0 || versions[0].Reason != history.Autosaved {
		t.Fatalf("versions after save: %v", versions)
	}
	store, _ := history.DefaultStore()
	data, err := store.Read(path, versions[0])
	if err != nil || !strings.Contains(string(data), `"rectangle"`) {
		t.Fatalf("newest version %q (%v)", data, err)
	}
}

func TestHeadlessRenameKeepsEditsSessionAndHistory(t *testing.T) {
	call, root, h := headlessFixture(t)
	created, _ := call("create_design", map[string]any{"name": "Login"})
	old := created["filePath"].(string)
	if _, text := call("save", map[string]any{"filePath": old}); text != "" {
		t.Fatal(text)
	}
	if len(versionsOf(t, old)) == 0 {
		t.Fatal("no version before the rename")
	}
	ps, err := projects.Load()
	if err != nil {
		t.Fatal(err)
	}
	ps[0].LastDesign = "Login.mqt"
	if err := projects.Save(ps); err != nil {
		t.Fatal(err)
	}

	// An unsaved edit travels with the session.
	if _, text := call("execute", map[string]any{"filePath": old, "input": "doc.create('rectangle',{width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	out, text := call("rename_design", map[string]any{"filePath": old, "name": "Sign in.mqt"})
	if text != "" {
		t.Fatal(text)
	}
	renamed := filepath.Join(root, ".maquette", "Sign in.mqt")
	if out["filePath"] != renamed || out["previousFilePath"] != old || out["ok"] != true || len(out) != 3 {
		t.Fatalf("result: %v", out)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old file remains: %v", err)
	}
	if h.sessions[renamed] == nil || h.sessions[old] != nil || !h.sessions[renamed].WS.Dirty {
		t.Fatalf("sessions after rename: %v", h.sessions)
	}
	if len(versionsOf(t, renamed)) == 0 || len(versionsOf(t, old)) != 0 {
		t.Fatal("history did not follow the file")
	}
	if ps, _ := projects.Load(); ps[0].LastDesign != "Sign in.mqt" {
		t.Fatalf("remembered design %q", ps[0].LastDesign)
	}

	if _, text := call("save", map[string]any{"filePath": renamed}); text != "" {
		t.Fatal(text)
	}
	saved, err := os.ReadFile(renamed)
	if err != nil || !strings.Contains(string(saved), `"rectangle"`) {
		t.Fatalf("save after rename wrote %q (%v)", saved, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("saving recreated the old file")
	}
	if _, text := call("execute", map[string]any{"filePath": renamed, "input": "doc.create('rectangle',{width:5,height:5})"}); text != "" {
		t.Fatal(text)
	}
}

func TestHeadlessRenameRefusals(t *testing.T) {
	call, root, _ := headlessFixture(t)
	created, _ := call("create_design", map[string]any{"name": "Login"})
	path := created["filePath"].(string)
	call("create_design", map[string]any{"name": "Notes"})
	for name, args := range map[string]map[string]any{
		"taken name":    {"filePath": path, "name": "Notes"},
		"path in name":  {"filePath": path, "name": "../escape"},
		"empty name":    {"filePath": path, "name": " "},
		"design system": {"filePath": filepath.Join(root, ".maquette", "Romlin.lib.mqt"), "name": "Brand"},
		"outside":       {"filePath": filepath.Join(t.TempDir(), "x.mqt"), "name": "y"},
	} {
		if _, text := call("rename_design", args); text == "" {
			t.Errorf("rename_design accepted %s", name)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a refused rename disturbed the design: %v", err)
	}
}

func TestHeadlessHostReportsModeAndWithholdsBrowser(t *testing.T) {
	call, _, h := headlessFixture(t)
	state, errText := call("get_app_state", nil)
	if errText != "" || state["mode"] != "headless" || state["app"] != "maquette" {
		t.Fatalf("get_app_state: %v %q", state, errText)
	}
	if slices.Contains(h.ToolNames(), "browser") {
		t.Fatalf("headless tools offer the browser: %v", h.ToolNames())
	}
	if _, err := h.Call("browser", json.RawMessage(`{"action":"load-page","url":"http://localhost:3000"}`)); err == nil {
		t.Fatal("browser ran without the app")
	}

	appHost := newTestHost(nil)
	got, err := appHost.Call("get_app_state", nil)
	if err != nil || got.(map[string]any)["mode"] != "app" {
		t.Fatalf("app get_app_state: %v %v", got, err)
	}
	if !slices.Contains(appHost.ToolNames(), "browser") {
		t.Fatalf("app tools lack the browser: %v", appHost.ToolNames())
	}
}
