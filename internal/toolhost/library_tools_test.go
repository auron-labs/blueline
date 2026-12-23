package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"blueline/internal/projects"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// libraryFixture is the project of projectToolsFixture with a design system
// Acme (brand colour, a radius, ink) next to Romlin, and a store that holds a
// library Kit with a Button filled by its primary token.
type libraryFixture struct {
	t     *testing.T
	call  func(name string, args map[string]any) (map[string]any, string)
	root  string
	h     *Host
	store libraries.Store
	kit   libraries.Library
	acme  string
}

func newLibraryFixture(t *testing.T) *libraryFixture {
	t.Helper()
	call, root, h := projectToolsFixture(t)
	f := &libraryFixture{t: t, call: call, root: root, h: h, store: libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}}
	h.UseLibraryStore(f.store)

	acme := ble.NewDesignSystem("Acme")
	acme.Variables = map[string]*ble.Variable{
		"brand":  {Type: "color", Value: "#1F6FEB"},
		"radius": {Type: "number", Value: json.Number("4")},
		"ink":    {Type: "color", Value: "#101010"},
	}
	f.acme = filepath.Join(root, ".blueline", "Acme.lib.ble")
	if _, err := designfile.Write(f.acme, acme); err != nil {
		t.Fatal(err)
	}
	f.kit = f.newGlobalKit("Kit")
	return f
}

func (f *libraryFixture) newGlobalKit(name string) libraries.Library {
	f.t.Helper()
	lib, err := f.store.CreateWith(name, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.editGlobal(lib, func(d *ble.Document) {
		d.AddChild(nil, ble.NewNode("button", "frame", map[string]any{
			"name": "Button", "reusable": true, "width": 80, "height": 40, "fill": "$primary",
		}))
	})
	lib, _, err = f.store.Read(lib.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return lib
}

func (f *libraryFixture) editGlobal(lib libraries.Library, fn func(*ble.Document)) {
	f.t.Helper()
	_, doc, err := f.store.Read(lib.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	fn(doc)
	if err := libraries.Save(lib.Path, doc); err != nil {
		f.t.Fatal(err)
	}
}

func (f *libraryFixture) must(name string, args map[string]any) map[string]any {
	f.t.Helper()
	out, errText := f.call(name, args)
	if errText != "" {
		f.t.Fatalf("%s: %s", name, errText)
	}
	return out
}

func (f *libraryFixture) refuses(name string, args map[string]any, want string) {
	f.t.Helper()
	out, errText := f.call(name, args)
	if errText == "" || !strings.Contains(errText, want) {
		f.t.Fatalf("%s %v = %v, %q; want an error containing %q", name, args, out, errText, want)
	}
}

// add vendors Kit into the project and returns the copy's file.
func (f *libraryFixture) add() string {
	f.t.Helper()
	out := f.must("add_library_to_project", map[string]any{"libraryId": f.kit.ID})
	return out["library"].(map[string]any)["filePath"].(string)
}

func (f *libraryFixture) homeDesign() string {
	f.t.Helper()
	return f.must("create_design", map[string]any{"name": "Home"})["filePath"].(string)
}

func list(m map[string]any, key string) []any { l, _ := m[key].([]any); return l }

func contractStates(out map[string]any) map[string]map[string]any {
	states := map[string]map[string]any{}
	for _, v := range list(out, "contract") {
		entry := v.(map[string]any)
		states[entry["name"].(string)] = entry
	}
	return states
}

func TestListLibrariesShowsGlobalAndProjectCopies(t *testing.T) {
	f := newLibraryFixture(t)
	listed := f.must("list_libraries", nil)
	global := list(listed, "global")
	if len(global) != 1 {
		t.Fatalf("global libraries: %v", listed)
	}
	kit := global[0].(map[string]any)
	if kit["name"] != "Kit" || kit["id"] != f.kit.ID || kit["inProject"] != false || kit["contractTokens"] != float64(3) {
		t.Fatalf("global entry: %v", kit)
	}
	if components := list(kit, "components"); len(components) != 1 || components[0].(map[string]any)["id"] != "button" {
		t.Fatalf("global components: %v", kit["components"])
	}
	if project := listed["project"].(map[string]any); len(list(project, "libraries")) != 0 || project["name"] != "Example" {
		t.Fatalf("project before adding: %v", project)
	}

	path := f.add()
	listed = f.must("list_libraries", nil)
	if listed["global"].([]any)[0].(map[string]any)["inProject"] != true {
		t.Fatalf("inProject after adding: %v", listed["global"])
	}
	copyEntry := list(listed["project"].(map[string]any), "libraries")[0].(map[string]any)
	status := copyEntry["status"].(map[string]any)
	if copyEntry["slug"] != "kit" || copyEntry["filePath"] != path || status["upToDate"] != true {
		t.Fatalf("vendored entry: %v", copyEntry)
	}
	if primary := contractStates(copyEntry)["primary"]; primary["bound"] != false || primary["value"] != "#2563EB" || primary["type"] != "color" {
		t.Fatalf("primary: %v", primary)
	}

	// Another project path is refused, and no project still lists the store.
	f.refuses("list_libraries", map[string]any{"projectPath": t.TempDir()}, "not a registered Blueline project")
	testEnv(f.h).active = func() *projects.Project { return nil }
	noProject := f.must("list_libraries", nil)
	if len(list(noProject, "global")) != 1 || noProject["project"] != nil || !strings.Contains(noProject["note"].(string), "No project is active") {
		t.Fatalf("without a project: %v", noProject)
	}
}

func TestCreateLibraryBuildsAContractAndOpensTheFile(t *testing.T) {
	f := newLibraryFixture(t)
	out := f.must("create_library", map[string]any{
		"name": "Acme UI", "description": "Buttons and inputs",
		"contract": []any{
			map[string]any{"name": "brand", "type": "color", "description": "Action colour", "default": "#112233"},
			map[string]any{"name": "gap", "type": "number", "default": 12},
		},
	})
	path := out["filePath"].(string)
	if f.h.sessions[path] == nil || out["name"] != "Acme UI" {
		t.Fatalf("created library is not open: %v %v", out, f.h.sessions)
	}
	states := contractStates(out)
	if len(states) != 2 || states["brand"]["value"] != "#112233" || states["gap"]["value"] != float64(12) || states["primary"] != nil {
		t.Fatalf("contract replaces the starter one: %v", states)
	}
	if first, _, err := f.store.Read(out["id"].(string)); err != nil || first.Revision != 1 {
		t.Fatalf("a created library starts at revision 1: %+v, %v", first, err)
	}
	_, doc, err := f.store.Read(out["id"].(string))
	if err != nil || doc.ComponentLibrary().Description != "Buttons and inputs" || len(doc.ComponentLibrary().Contract) != 2 {
		t.Fatalf("stored library: %v, %v", doc.ComponentLibrary(), err)
	}

	// Components are built with execute on the opened file and saved as a new revision.
	f.must("execute", map[string]any{"filePath": path, "input": `doc.create("frame", {reusable: true, name: "Chip", width: 40, height: 20, fill: "$brand"})`})
	f.must("save", map[string]any{"filePath": path})
	stored, _, err := f.store.Read(out["id"].(string))
	if err != nil || stored.Revision != 2 {
		t.Fatalf("saved library revision: %+v, %v", stored, err)
	}
	_, saved, _ := f.store.Read(out["id"].(string))
	if len(saved.Components()) != 1 {
		t.Fatalf("saved library components: %d", len(saved.Components()))
	}

	// A default method with no contract keeps the starter tokens.
	starter := f.must("create_library", map[string]any{"name": "Plain"})
	if len(contractStates(starter)) != 3 {
		t.Fatalf("starter contract: %v", starter["contract"])
	}
}

func TestCreateLibraryRefusals(t *testing.T) {
	f := newLibraryFixture(t)
	before, _ := f.store.List()
	f.refuses("create_library", map[string]any{"name": " "}, "name required")
	f.refuses("create_library", map[string]any{"name": "Bad", "contract": []any{map[string]any{"name": "c", "type": "color", "default": "red"}}}, "not a hex colour")
	f.refuses("create_library", map[string]any{"name": "Bad", "contract": []any{map[string]any{"name": "a b", "type": "color"}}}, "invalid token name")
	f.refuses("create_library", map[string]any{"name": "Bad", "contract": []any{map[string]any{"name": "c", "type": "date"}}}, "date")
	f.refuses("create_library", map[string]any{"name": "Bad", "contract": []any{map[string]any{"name": "c", "type": "color"}, map[string]any{"name": "c", "type": "color"}}}, "already exists")
	if after, _ := f.store.List(); len(after) != len(before) {
		t.Fatalf("a refused create left %d libraries, was %d", len(after), len(before))
	}
}

func TestAddLibraryToProject(t *testing.T) {
	f := newLibraryFixture(t)
	f.refuses("add_library_to_project", map[string]any{}, "libraryId")
	f.refuses("add_library_to_project", map[string]any{"libraryId": "nothing"}, "no library")
	out := f.must("add_library_to_project", map[string]any{"libraryId": "kit"}) // by name
	lib := out["library"].(map[string]any)
	if lib["slug"] != "kit" || lib["id"] != f.kit.ID || len(list(lib, "components")) != 1 {
		t.Fatalf("added: %v", lib)
	}
	f.refuses("add_library_to_project", map[string]any{"libraryId": f.kit.ID}, "already in this project")

	// A library with unsaved edits in an open session is not copied half done.
	other := f.must("create_library", map[string]any{"name": "Other"})
	f.must("execute", map[string]any{"filePath": other["filePath"], "input": `doc.create("frame", {reusable: true})`})
	f.refuses("add_library_to_project", map[string]any{"libraryId": other["id"]}, "unsaved changes")
}

func TestUseAndStopUsingALibrary(t *testing.T) {
	f := newLibraryFixture(t)
	f.refuses("use_library", map[string]any{"filePath": f.homeDesign(), "library": "kit"}, "has none")
	f.add()
	home := f.homeDesign()
	f.refuses("use_library", map[string]any{"filePath": home, "library": "nope"}, "available: kit")
	f.refuses("use_library", map[string]any{"filePath": home}, "filePath and library required")

	out := f.must("use_library", map[string]any{"filePath": home, "library": "Kit"})
	alias := out["alias"].(string)
	components := list(out, "components")
	if alias == "" || len(components) != 1 || components[0].(map[string]any)["id"] != alias+":button" {
		t.Fatalf("use_library: %v", out)
	}
	s := f.h.sessions[home]
	if s.WS.UndoDepth() != 1 || len(s.Doc.ImportAliases(f.vendoredPath())) != 1 {
		t.Fatalf("use is not one undoable import: depth %d", s.WS.UndoDepth())
	}
	if again := f.must("use_library", map[string]any{"filePath": home, "library": "kit"}); again["unchanged"] != true || s.WS.UndoDepth() != 1 {
		t.Fatalf("using twice: %v", again)
	}

	f.must("execute", map[string]any{"filePath": home, "input": `doc.create("ref", {ref: "` + alias + `:button", x: 10, y: 10})`})
	f.refuses("stop_using_library", map[string]any{"filePath": home, "library": "kit"}, "still used")
	f.must("execute", map[string]any{"filePath": home, "input": `for (const id of doc.nodes()) { if (doc.get(id, "ref")) doc.remove(id); }`})
	if stopped := f.must("stop_using_library", map[string]any{"filePath": home, "library": "kit"}); stopped["ok"] != true || len(s.Doc.Imports) != 0 {
		t.Fatalf("stop using: %v %v", stopped, s.Doc.Imports)
	}
	if again := f.must("stop_using_library", map[string]any{"filePath": home, "library": "kit"}); again["unchanged"] != true {
		t.Fatalf("stopping twice: %v", again)
	}
}

func (f *libraryFixture) vendoredPath() string {
	f.t.Helper()
	return filepath.Join(f.root, ".blueline", "libraries", "kit", "kit.lib.ble")
}

func TestBindLibraryTokensProposesBeforeApplying(t *testing.T) {
	f := newLibraryFixture(t)
	f.add()
	f.refuses("bind_library_tokens", map[string]any{"library": "kit"}, "nothing to do")
	// Romlin sits next to Acme, so the system must be named.
	f.refuses("bind_library_tokens", map[string]any{"library": "kit", "autoMatch": true}, "several design systems")

	out := f.must("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Acme", "autoMatch": true})
	suggested := out["suggestedBindings"].(map[string]any)
	if suggested["primary"] != "brand" || suggested["radius"] != "radius" || suggested["font-sans"] != nil || len(list(out, "proposals")) != 2 {
		t.Fatalf("proposals: %v", out)
	}
	for name, state := range contractStates(out) {
		if state["bound"] != false {
			t.Fatalf("autoMatch applied %s: %v", name, state)
		}
	}
	if saved, _ := os.ReadFile(f.vendoredPath()); strings.Contains(string(saved), "Acme") {
		t.Fatal("autoMatch wrote the design system into the library")
	}

	// The agent passes back the matches it accepts.
	out = f.must("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Acme", "bindings": suggested})
	states := contractStates(out)
	if states["primary"]["bound"] != true || !strings.HasSuffix(states["primary"]["value"].(string), ":brand") || states["font-sans"]["bound"] != false {
		t.Fatalf("after binding: %v", states)
	}
	if ds := out["designSystem"].(map[string]any); ds["name"] != "Acme" {
		t.Fatalf("design system: %v", ds)
	}
	// The binding sticks without naming the system again; autoMatch no longer proposes bound tokens.
	again := f.must("bind_library_tokens", map[string]any{"library": "kit", "autoMatch": true})
	if len(list(again, "proposals")) != 0 {
		t.Fatalf("proposals for bound tokens: %v", again["proposals"])
	}

	out = f.must("bind_library_tokens", map[string]any{"library": "kit", "unbind": []any{"primary"}})
	if state := contractStates(out)["primary"]; state["bound"] != false || state["value"] != "#2563EB" {
		t.Fatalf("after unbind: %v", state)
	}
}

func TestBindLibraryTokensLiteralsAndRefusals(t *testing.T) {
	f := newLibraryFixture(t)
	vendored := f.add()
	before, _ := os.ReadFile(vendored)

	out := f.must("bind_library_tokens", map[string]any{"library": "kit", "bindings": map[string]any{"primary": map[string]any{"literal": "#FF0000"}, "radius": map[string]any{"literal": 6}}})
	if states := contractStates(out); states["primary"]["value"] != "#FF0000" || states["radius"]["value"] != float64(6) || out["designSystem"] != nil {
		t.Fatalf("literals: %v", states)
	}
	f.must("bind_library_tokens", map[string]any{"library": "kit", "unbind": []any{"primary", "radius"}})

	for want, bindings := range map[string]map[string]any{
		"not a contract token":                  {"nope": "brand"},
		"is a color but radius is a number":     {"primary": "radius"},
		"has no token ghost":                    {"primary": "ghost"},
		"binding for radius":                    {"radius": map[string]any{"literal": "wide"}},
		"use a design-system token name":        {"primary": map[string]any{"token": "brand", "literal": "#fff"}},
		"binding for primary: token name is em": {"primary": ""},
	} {
		f.refuses("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Acme", "bindings": bindings}, want)
	}
	f.refuses("bind_library_tokens", map[string]any{"library": "kit", "unbind": []any{"primary"}}, "not bound")
	f.refuses("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Missing", "bindings": map[string]any{"primary": "brand"}}, "not found")
	f.refuses("bind_library_tokens", map[string]any{"library": "ghost", "autoMatch": true}, "available: kit")
	if after, _ := os.ReadFile(vendored); string(after) != string(before) {
		t.Fatal("a refused binding changed the library")
	}
}

func TestBindingReachesOpenDesignsAndAppState(t *testing.T) {
	f := newLibraryFixture(t)
	f.add()
	home := f.homeDesign()
	alias := f.must("use_library", map[string]any{"filePath": home, "library": "kit"})["alias"].(string)
	f.must("execute", map[string]any{"filePath": home, "input": `doc.create("ref", {ref: "` + alias + `:button"})`})

	style := func() map[string]any {
		out := f.must("get_style", map[string]any{"name": "document", "filePath": home})
		return out
	}
	libs := list(style(), "libraries")
	if len(libs) != 1 {
		t.Fatalf("get_style libraries: %v", style())
	}
	lib := libs[0].(map[string]any)
	if lib["alias"] != alias || lib["name"] != "Kit" || lib["componentCount"] != float64(1) {
		t.Fatalf("library context: %v", lib)
	}
	f.must("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Acme", "bindings": map[string]any{"primary": "brand"}})
	contract := contractStates(list(style(), "libraries")[0].(map[string]any))
	if contract["primary"]["bound"] != true || contract["radius"]["bound"] != false {
		t.Fatalf("the open design does not see the binding: %v", contract)
	}

	state := f.must("get_app_state", nil)
	docs := list(state, "documents")
	var summary map[string]any
	for _, d := range docs {
		if d.(map[string]any)["filePath"] == home {
			summary = list(d.(map[string]any), "libraries")[0].(map[string]any)
		}
	}
	if summary["alias"] != alias || summary["components"] != float64(1) || len(summary["boundTokens"].([]any)) != 1 || len(summary["unboundTokens"].([]any)) != 2 {
		t.Fatalf("app state library summary: %v", summary)
	}
	if projectLibs := list(state, "libraries"); len(projectLibs) != 1 || projectLibs[0].(map[string]any)["slug"] != "kit" {
		t.Fatalf("app state project libraries: %v", state["libraries"])
	}
}

func TestLibraryUpdateToolsPreviewApplyAndConfirmLocalEdits(t *testing.T) {
	f := newLibraryFixture(t)
	vendored := f.add()
	f.must("bind_library_tokens", map[string]any{"library": "kit", "designSystem": "Acme", "bindings": map[string]any{"primary": "brand", "radius": "radius"}})
	home := f.homeDesign()
	alias := f.must("use_library", map[string]any{"filePath": home, "library": "kit"})["alias"].(string)
	f.must("execute", map[string]any{"filePath": home, "input": `doc.create("ref", {ref: "` + alias + `:button"})`})
	f.must("save", map[string]any{"filePath": home})

	if up := f.must("get_library_update", map[string]any{"library": "kit"}); up["status"].(map[string]any)["upToDate"] != true || !strings.Contains(up["note"].(string), "nothing to update") {
		t.Fatalf("up to date: %v", up)
	}
	if noop := f.must("apply_library_update", map[string]any{"library": "kit"}); noop["updated"] != false {
		t.Fatalf("applying nothing: %v", noop)
	}

	// Revision 2 drops the Button, adds a Chip and removes the radius token.
	f.editGlobal(f.kit, func(d *ble.Document) {
		d.FindLocal("button").Remove()
		d.AddChild(nil, ble.NewNode("chip", "frame", map[string]any{"name": "Chip", "reusable": true, "width": 40, "height": 20, "fill": "$primary"}))
		if err := d.RemoveContractToken("radius", true); err != nil {
			t.Fatal(err)
		}
	})
	listed := f.must("list_libraries", nil)
	if status := list(listed["project"].(map[string]any), "libraries")[0].(map[string]any)["status"].(map[string]any); status["updateAvailable"] != true || status["globalRevision"] != float64(3) {
		t.Fatalf("status after a global change: %v", status)
	}

	plan := f.must("get_library_update", map[string]any{"library": "kit"})
	diff := plan["diff"].(map[string]any)
	if len(list(diff, "componentsAdded")) != 1 || len(list(diff, "componentsRemoved")) != 1 || len(list(diff, "tokensRemoved")) != 1 {
		t.Fatalf("diff: %v", diff)
	}
	breaking := list(plan, "breakingUsages")
	if len(breaking) != 1 || breaking[0].(map[string]any)["filePath"] != home {
		t.Fatalf("breaking usages: %v", plan["breakingUsages"])
	}
	if losses := list(plan, "bindingLosses"); len(losses) != 1 || losses[0].(map[string]any)["token"] != "radius" {
		t.Fatalf("binding losses: %v", plan["bindingLosses"])
	}
	if now, _ := os.ReadFile(vendored); strings.Contains(string(now), `"chip"`) {
		t.Fatal("previewing an update changed the copy")
	}

	// Local edits to the copy need the user's agreement.
	delete(f.h.sessions, vendored)
	copyDoc := loadForTest(t, vendored)
	copyDoc.Variables["private"] = &ble.Variable{Type: "string", Value: "x"}
	if _, err := designfile.Write(vendored, copyDoc); err != nil {
		t.Fatal(err)
	}
	confirm := f.must("apply_library_update", map[string]any{"library": "kit"})
	if confirm["ok"] != false || confirm["needsConfirmation"] != true || !strings.Contains(confirm["message"].(string), "Ask the user") {
		t.Fatalf("local edits: %v", confirm)
	}
	if now, _ := os.ReadFile(vendored); strings.Contains(string(now), `"chip"`) {
		t.Fatal("the unconfirmed update changed the copy")
	}

	done := f.must("apply_library_update", map[string]any{"library": "kit", "overwriteLocal": true})
	if done["updated"] != true || done["fromRevision"] != float64(2) || done["toRevision"] != float64(3) {
		t.Fatalf("applied: %v", done)
	}
	if dropped := list(done, "droppedBindings"); len(dropped) != 1 || dropped[0].(map[string]any)["token"] != "radius" {
		t.Fatalf("dropped bindings: %v", done["droppedBindings"])
	}
	if len(list(done, "breakingUsages")) != 1 {
		t.Fatalf("breaking usages after apply: %v", done)
	}
	after := f.must("list_libraries", nil)
	entry := list(after["project"].(map[string]any), "libraries")[0].(map[string]any)
	states := contractStates(entry)
	if entry["status"].(map[string]any)["upToDate"] != true || states["primary"]["bound"] != true || states["radius"] != nil {
		t.Fatalf("after the update: %v", entry)
	}
	f.refuses("get_library_update", map[string]any{"library": "ghost"}, "available: kit")
}

func loadForTest(t *testing.T, path string) *ble.Document {
	t.Helper()
	d, err := designfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestATurnMayEditALibraryItCreatedButNotOthers(t *testing.T) {
	f := newLibraryFixture(t)
	project := projects.Project{Name: "Example", Path: f.root}
	token, err := f.h.beginTurnAs("", &project, filepath.Join(f.root, ".blueline", "Home.ble"))
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string, args map[string]any) (any, error) {
		raw, _ := json.Marshal(args)
		return f.h.callFrom(token, name, raw)
	}
	if _, err := call("execute", map[string]any{"filePath": f.kit.Path, "input": "1"}); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
		t.Fatalf("a turn reached a stored library: %v", err)
	}
	created, err := call("create_library", map[string]any{"name": "Fresh"})
	if err != nil {
		t.Fatal(err)
	}
	path := created.(map[string]any)["filePath"].(string)
	if _, err := call("execute", map[string]any{"filePath": path, "input": `doc.create("frame", {reusable: true})`}); err != nil {
		t.Fatalf("the creating turn cannot edit its library: %v", err)
	}
	if _, err := call("execute", map[string]any{"filePath": f.kit.Path, "input": "1"}); err == nil {
		t.Fatal("creating one library opened the whole store to the turn")
	}
	// A turn names only its own project.
	if _, err := call("list_libraries", map[string]any{"projectPath": t.TempDir()}); err == nil {
		t.Fatal("a turn listed another project")
	}
	if _, err := call("list_libraries", map[string]any{"projectPath": f.root}); err != nil {
		t.Fatalf("a turn cannot name its own project: %v", err)
	}
}

func TestLibraryPromptNamesLibrariesCompactly(t *testing.T) {
	many := make([]ble.LibraryComponent, 0, 30)
	for i := range 30 {
		many = append(many, ble.LibraryComponent{ID: "kit:c" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "C"})
	}
	got := libraryPrompt([]ble.LibraryContext{{
		Alias: "kit", Name: "Kit", ComponentCount: 30, Components: many,
		Contract: []ble.LibraryContractState{{Name: "primary", Bound: true}, {Name: "radius"}},
	}})
	for _, want := range []string{`"Kit"`, `alias "kit"`, "kit:caa", "and 18 more", "radius"} {
		if !strings.Contains(got, want) {
			t.Errorf("library prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "primary") || strings.Contains(got, "kit:cma") {
		t.Errorf("library prompt names a bound token or lists beyond the cap:\n%s", got)
	}
	if libraryPrompt(nil) != "" {
		t.Error("no libraries should add nothing to the prompt")
	}
}

func TestSkillDocumentsEveryLibraryTool(t *testing.T) {
	var skill strings.Builder
	for _, name := range skillFileNames() {
		skill.WriteString(ReadSkill(name))
	}
	for _, name := range []string{"list_libraries", "create_library", "add_library_to_project", "use_library", "stop_using_library", "bind_library_tokens", "get_library_update", "apply_library_update"} {
		if !strings.Contains(skill.String(), "`"+name) {
			t.Errorf("the skill files do not document %s", name)
		}
	}
	if !strings.Contains(ReadSkill("component-libraries.md"), "`bind_library_tokens") {
		t.Error("the component library guide does not document bind_library_tokens")
	}
}

func TestCreateLibraryInstallsEachStarterOnce(t *testing.T) {
	f := newLibraryFixture(t)
	for _, starter := range seed.Starters {
		out := f.must("create_library", map[string]any{"starter": starter.Key})
		if out["installed"] != true || out["id"] != starter.ID || out["revision"] != float64(1) {
			t.Fatalf("%s install: %v", starter.Key, out)
		}
		again := f.must("create_library", map[string]any{"starter": starter.Key})
		if again["installed"] != false || again["id"] != starter.ID {
			t.Fatalf("%s: second call must return the installed copy: %v", starter.Key, again)
		}
		// It is a normal global library: add it to the project with the usual tool.
		added := f.must("add_library_to_project", map[string]any{"libraryId": starter.ID})
		if added["ok"] != true {
			t.Fatalf("%s add: %v", starter.Key, added)
		}
	}
	for args, want := range map[string]string{`{"starter":"other"}`: `"shadcn", "uiarc"`, `{"starter":"uiarc","name":"Mine"}`: "fixed name"} {
		var payload map[string]any
		_ = json.Unmarshal([]byte(args), &payload)
		if _, errText := f.call("create_library", payload); !strings.Contains(errText, want) {
			t.Errorf("%s: error %q, want %q", args, errText, want)
		}
	}
}
