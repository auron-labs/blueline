package toolhost

import (
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectToolsFixture serves a tool host whose "editor" opens a design as a
// registered session and renames its file, as the real editor does.
func projectToolsFixture(t *testing.T) (call func(name string, args map[string]any) (map[string]any, string), root string, h *Host) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root = docpath.Canonical(t.TempDir()) // macOS temp dirs sit behind the /var symlink
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	writeSystemFixture(t, filepath.Join(root, ".blueline"), "Romlin")

	h = newTestHost(nil)
	testEnv(h).active = func() *projects.Project { return &project }
	testEnv(h).open = func(path string) (string, error) {
		if key := h.sessionKey(path); key != "" {
			return key, nil
		}
		doc, err := designfile.Load(path)
		if err != nil {
			return "", err
		}
		s := session.New(doc)
		s.Save = saveTo(s, path)
		h.RegisterSession("", path, s)
		return path, nil
	}
	testEnv(h).rename = func(from, to string) (string, error) {
		key, err := h.env.OpenDesign(from)
		if err != nil {
			return "", err
		}
		h.sessions[key].Save = saveTo(h.sessions[key], to)
		return to, os.Rename(from, to)
	}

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

func saveTo(s *session.Session, path string) func() error {
	return func() error { _, err := designfile.Write(path, s.Doc); return err } // seals a library like the editor does
}

func TestProjectToolsListCreateOpenRenameSave(t *testing.T) {
	call, root, h := projectToolsFixture(t)
	must := func(name string, args map[string]any) map[string]any {
		t.Helper()
		out, errText := call(name, args)
		if errText != "" {
			t.Fatalf("%s: %s", name, errText)
		}
		return out
	}

	listed := must("list_designs", nil)
	systems := listed["designSystems"].([]any)
	if len(listed["designs"].([]any)) != 0 || len(systems) != 1 || systems[0].(map[string]any)["name"] != "Romlin" {
		t.Fatalf("empty project listing: %v", listed)
	}

	// A client outside the Agent panel creates into the active project.
	created := must("create_design", map[string]any{"name": "Sign in", "designSystem": "romlin"})
	signIn := created["filePath"].(string)
	if filepath.Join(root, ".blueline", "Sign in.ble") != signIn || h.sessions[signIn] == nil {
		t.Fatalf("created %q; sessions %v", signIn, h.sessions)
	}
	plain := must("create_design", map[string]any{"name": "Notes"})["filePath"].(string)
	if err := h.sessions[signIn].WS.SetMetadata("route", "/sign-in"); err != nil {
		t.Fatal(err)
	}
	must("save", map[string]any{"filePath": signIn})

	listed = must("list_designs", nil)
	designs := map[string]map[string]any{}
	for _, d := range listed["designs"].([]any) {
		entry := d.(map[string]any)
		designs[entry["name"].(string)] = entry
	}
	if len(designs) != 2 || designs["Sign in"]["designSystem"] != "Romlin" || designs["Sign in"]["open"] != true || designs["Notes"]["designSystem"] != nil {
		t.Fatalf("listing after create: %v", listed["designs"])
	}
	if meta, _ := designs["Sign in"]["metadata"].(map[string]any); meta["route"] != "/sign-in" || designs["Notes"]["metadata"] != nil {
		t.Fatalf("listing metadata: %v", listed["designs"])
	}
	if listed["project"].(map[string]any)["name"] != "Example" {
		t.Fatalf("project: %v", listed["project"])
	}

	// Renaming moves the file and the open session; the old path stops working.
	renamed := must("rename_design", map[string]any{"filePath": signIn, "name": "Log in.ble"})["filePath"].(string)
	if filepath.Base(renamed) != "Log in.ble" {
		t.Fatalf("renamed to %q", renamed)
	}
	if _, err := os.Stat(signIn); !os.IsNotExist(err) {
		t.Fatalf("old file remains: %v", err)
	}
	if h.sessions[renamed] == nil || h.sessions[signIn] != nil {
		t.Fatalf("session registration after rename: %v", h.sessions)
	}
	if _, text := call("execute", map[string]any{"filePath": renamed, "input": "doc.create('rectangle',{width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	must("save", map[string]any{"filePath": renamed})
	saved, err := os.ReadFile(renamed)
	if err != nil || !strings.Contains(string(saved), `"rectangle"`) {
		t.Fatalf("save after rename wrote %q (%v)", saved, err)
	}

	for name, args := range map[string]map[string]any{
		"taken name":     {"filePath": renamed, "name": "Notes"},
		"path in name":   {"filePath": renamed, "name": "../escape"},
		"empty name":     {"filePath": renamed, "name": " "},
		"design system":  {"filePath": filepath.Join(root, ".blueline", "Romlin.lib.ble"), "name": "Brand"},
		"outside":        {"filePath": filepath.Join(t.TempDir(), "x.ble"), "name": "y"},
		"relative path":  {"filePath": "Notes.ble", "name": "y"},
		"missing design": {"filePath": filepath.Join(root, ".blueline", "Ghost.ble"), "name": "y"},
	} {
		if _, text := call("rename_design", args); text == "" {
			t.Errorf("rename_design accepted %s", name)
		}
	}
	if _, err := os.Stat(plain); err != nil {
		t.Fatalf("a rejected rename disturbed %s: %v", plain, err)
	}

	// Designs that are not open open on demand, for open_design and for edits.
	closedA, err := projects.CreateDesignIn(projects.Project{Name: "Example", Path: root}, "", "Closed A")
	if err != nil {
		t.Fatal(err)
	}
	closedB, err := projects.CreateDesignIn(projects.Project{Name: "Example", Path: root}, "", "Closed B")
	if err != nil {
		t.Fatal(err)
	}
	if h.sessions[closedA] != nil || h.sessions[closedB] != nil {
		t.Fatal("fixture designs already open")
	}
	must("open_design", map[string]any{"filePath": closedA})
	if h.sessions[closedA] == nil {
		t.Fatal("open_design did not open the design")
	}
	if _, text := call("execute", map[string]any{"filePath": closedB, "input": "doc.create('rectangle',{width:5,height:5})"}); text != "" {
		t.Fatal(text)
	}
	if s := h.sessions[closedB]; s == nil || s.WS.UndoDepth() != 1 {
		t.Fatal("execute on a closed design did not open it with one undoable edit")
	}
	if _, text := call("open_design", map[string]any{"filePath": filepath.Join(t.TempDir(), "x.ble")}); text == "" {
		t.Error("open_design accepted a file outside every project")
	}
	if _, text := call("execute", map[string]any{"filePath": "/elsewhere/x.ble", "input": "1"}); !strings.Contains(text, "document not open") {
		t.Errorf("execute on an unrelated path: %q", text)
	}
}

func TestProjectToolsNeedAProject(t *testing.T) {
	call, _, h := projectToolsFixture(t)
	testEnv(h).active = func() *projects.Project { return nil }
	for _, name := range []string{"list_designs", "create_design"} {
		if _, text := call(name, map[string]any{"name": "x"}); !strings.Contains(text, "no Blueline project is active") {
			t.Errorf("%s without a project: %q", name, text)
		}
	}
	// An Agent panel turn acts on its own project, whatever else is focused.
	other := projects.Project{Name: "Other", Path: t.TempDir()}
	token, err := h.beginTurnAs("", &other, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.callFrom(token, "list_designs", nil); err != nil {
		t.Errorf("turn project not used: %v", err)
	}
}

func TestServeActsOnTheProjectTheCallerNames(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	var registered []projects.Project
	roots := make([]string, 2)
	for i, name := range []string{"First", "Second"} {
		roots[i] = docpath.Canonical(t.TempDir())
		var err error
		if registered, _, err = projects.Register(registered, name, roots[i]); err != nil {
			t.Fatal(err)
		}
	}
	active := registered[0]

	h := newTestHost(nil)
	env := testEnv(h)
	env.active = func() *projects.Project { return &active }
	env.projectList = func() []projects.Project { return registered }
	env.open = func(path string) (string, error) {
		doc, err := designfile.Load(path)
		if err != nil {
			return "", err
		}
		s := session.New(doc)
		s.Save = saveTo(s, path)
		h.RegisterSession("", path, s)
		return path, nil
	}

	serve := func(root, name string, payload string) map[string]any {
		t.Helper()
		raw, err := h.Serve("client", root, "", name, json.RawMessage(payload))
		if err != nil {
			t.Fatalf("%s in %q: %v", name, root, err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	designPath := func(root, name string) string { return filepath.Join(root, ".blueline", name+".ble") }

	// The same folder spelled with a redundant element still matches.
	spelled := filepath.Join(roots[1], ".")
	created := serve(spelled, "create_design", `{"name":"Elsewhere"}`)
	if created["filePath"] != designPath(roots[1], "Elsewhere") {
		t.Fatalf("created %v, want it in the second project", created["filePath"])
	}
	if names := listedDesignNames(serve(roots[1], "list_designs", "")); len(names) != 1 || names[0] != "Elsewhere" {
		t.Fatalf("second project lists %v", names)
	}
	if names := listedDesignNames(serve(roots[0], "list_designs", "")); len(names) != 0 {
		t.Fatalf("first project lists %v", names)
	}

	// No root, or one that is not registered, acts on the active project.
	for _, root := range []string{"", t.TempDir()} {
		created = serve(root, "create_design", `{"name":"Here"}`)
		if created["filePath"] != designPath(roots[0], "Here") {
			t.Fatalf("root %q created %v, want it in the active project", root, created["filePath"])
		}
		if err := os.Remove(designPath(roots[0], "Here")); err != nil {
			t.Fatal(err)
		}
		h.sessions = map[string]*session.Session{}
	}
}

func listedDesignNames(listing map[string]any) []string {
	designs := listing["designs"].([]any)
	names := make([]string, 0, len(designs))
	for _, d := range designs {
		names = append(names, d.(map[string]any)["name"].(string))
	}
	return names
}
