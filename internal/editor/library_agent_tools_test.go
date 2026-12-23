package editor

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestAgentToolsAddUseBindAndPlaceALibrary plays an agent asked to "add the
// Kit library to this project and bind it to the Acme design system" using
// only the library tools, execute and save. The saved mockup renders the
// library's Button in Acme's brand colour, per mode.
func TestAgentToolsAddUseBindAndPlaceALibrary(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := docpath.Canonical(t.TempDir())
	registered, _, err := projects.Register(nil, "Acme", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	if err := projects.Initialize(project); err != nil {
		t.Fatal(err)
	}
	system := ble.NewDesignSystem("Acme")
	system.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	system.Variables = map[string]*ble.Variable{
		"brand": {Type: "color", Value: []any{
			map[string]any{"value": "#1F6FEB", "theme": map[string]any{"mode": "Light"}},
			map[string]any{"value": "#FFB703", "theme": map[string]any{"mode": "Dark"}},
		}},
	}
	if _, err := designfile.Write(filepath.Join(projects.DesignDir(root), "Acme.lib.ble"), system); err != nil {
		t.Fatal(err)
	}
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	libraryWithButton(t, store, "Kit")

	h := toolhost.NewHeadlessHost(&project, toolhost.RefuseToAsk)
	h.UseLibraryStore(store)
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(args)
		out, err := h.Call(name, payload)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		return m
	}

	// Find the library, add it, and make a mockup bound to Acme that uses it.
	listed := call("list_libraries", nil)
	kit := listed["global"].([]any)[0].(map[string]any)
	call("add_library_to_project", map[string]any{"libraryId": kit["id"]})
	mockup := call("create_design", map[string]any{"name": "Home", "designSystem": "Acme"})["filePath"].(string)
	used := call("use_library", map[string]any{"filePath": mockup, "library": "Kit"})
	alias := used["alias"].(string)

	// Unbound, the Button shows the library's own default.
	place := `doc.create("ref", {ref: "` + alias + `:button", x: 10, y: 10})`
	call("execute", map[string]any{"filePath": mockup, "input": place})
	doc := h.Session(mockup).Doc
	if got := pixelAt(doc, 30, 30); got != libDefault {
		t.Fatalf("unbound Button = %v, want the library default %v", got, libDefault)
	}

	// autoMatch only proposes; the agent applies what it accepts.
	proposed := call("bind_library_tokens", map[string]any{"library": "Kit", "autoMatch": true})
	suggested, _ := proposed["suggestedBindings"].(map[string]any)
	if suggested["primary"] != "brand" {
		t.Fatalf("auto-match proposals: %v", proposed)
	}
	if got := pixelAt(doc, 30, 30); got != libDefault {
		t.Fatalf("proposing changed the Button to %v", got)
	}
	call("bind_library_tokens", map[string]any{"library": "Kit", "bindings": map[string]any{"primary": suggested["primary"]}})
	if got := pixelAt(doc, 30, 30); got != lightBrand {
		t.Fatalf("bound Button in the open mockup = %v, want Acme's brand %v", got, lightBrand)
	}

	// The saved file renders the same, in each mode, with no editor state.
	call("save", map[string]any{"filePath": mockup})
	saved := readMockup(t, mockup)
	if got := pixelAt(saved, 30, 30); got != lightBrand {
		t.Fatalf("saved mockup Button = %v, want %v", got, lightBrand)
	}
	saved.ThemeOverride = ble.Theme{"mode": "Dark"}
	if got := pixelAt(saved, 30, 30); got != darkBrand {
		t.Fatalf("saved mockup Button in Dark = %v, want %v", got, darkBrand)
	}

	// The agent's context names the library and that it is bound.
	style := call("get_style", map[string]any{"name": "document", "filePath": mockup})
	lib := style["libraries"].([]any)[0].(map[string]any)
	if lib["alias"] != alias || lib["componentCount"] != float64(1) {
		t.Fatalf("get_style libraries: %v", style["libraries"])
	}
	if _, err := os.Stat(filepath.Join(projects.DesignDir(root), "libraries", "kit", "kit.lib.ble")); err != nil {
		t.Fatal(err)
	}
}
