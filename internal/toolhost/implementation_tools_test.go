package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var trackingTools = []string{"mark_implemented", "get_implementation_status", "unlink_implementation", "ignore_implementation"}

// trackedProject is a project whose Home design has a screen and a nested
// layer, with one code file. The host's active project is this one.
func trackedProject(t *testing.T, tracking bool) (h *Host, root, home string) {
	t.Helper()
	root = docpath.Canonical(t.TempDir())
	d := ble.NewDocument()
	d.AddChild(nil, ble.NewNode("screen", "frame", map[string]any{"name": "Screen", "width": 320, "height": 200}))
	d.AddChild(d.FindLocal("screen"), ble.NewNode("label", "text", map[string]any{"content": "Hi"}))
	d.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"reusable": true, "x": 400}))
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(root, ".blueline", "Home.ble")
	for path, content := range map[string][]byte{home: data, filepath.Join(root, "src", "App.tsx"): []byte("app")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := implementation.SetEnabled(root, tracking); err != nil {
		t.Fatal(err)
	}
	project := projects.Project{Name: "Example", Path: root}
	h = newTestHost(nil)
	testEnv(h).active = func() *projects.Project { return &project }
	return h, root, home
}

func callJSON(t *testing.T, h *Host, name string, args map[string]any) map[string]any {
	t.Helper()
	payload, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	result, err := h.Call(name, payload)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	data, _ := json.Marshal(result)
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTrackingToolsAreRefusedWhenTrackingIsOff(t *testing.T) {
	h, _, home := trackedProject(t, false)
	for _, name := range trackingTools {
		_, err := h.Call(name, json.RawMessage(`{"filePath":`+jsonOf(t, home)+`,"nodeId":"screen","codePaths":["src/App.tsx"]}`))
		if err == nil || !strings.Contains(err.Error(), "implementation tracking is off") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if slices.ContainsFunc(h.ToolNames(), func(n string) bool { return slices.Contains(trackingTools, n) }) {
		t.Errorf("tool names offer the tracking tools: %v", h.ToolNames())
	}
}

func TestImplementationToolsTrackADesignsNodes(t *testing.T) {
	h, root, home := trackedProject(t, true)
	if !slices.Contains(h.ToolNames(), "mark_implemented") {
		t.Fatalf("tool names lack the tracking tools: %v", h.ToolNames())
	}
	args := func(node string, more map[string]any) map[string]any {
		m := map[string]any{"filePath": home, "nodeId": node}
		maps.Copy(m, more)
		return m
	}
	for _, bad := range []map[string]any{
		args("label", map[string]any{"codePaths": []string{"src/App.tsx"}}),
		args("screen", nil),
		args("screen", map[string]any{"codePaths": []string{"src/Missing.tsx"}}),
		args("screen", map[string]any{"codePaths": []string{"../escape.ts"}}),
	} {
		payload, _ := json.Marshal(bad)
		if _, err := h.Call("mark_implemented", payload); err == nil {
			t.Errorf("mark_implemented accepted %v", bad)
		}
	}

	callJSON(t, h, "mark_implemented", args("screen", map[string]any{"codePaths": []string{"src/App.tsx"}}))
	status := callJSON(t, h, "get_implementation_status", map[string]any{"filePath": home})
	design := status["designs"].([]any)[0].(map[string]any)
	links := design["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["status"] != "in_sync" || links[0].(map[string]any)["nodeName"] != "Screen" {
		t.Fatalf("status after marking: %v", status)
	}
	unlinked := design["unlinked"].([]any)
	if len(unlinked) != 1 || unlinked[0].(map[string]any)["id"] != "card" {
		t.Fatalf("unlinked: %v", unlinked)
	}

	// An open design counts with its unsaved edits.
	d, err := designfile.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	d.FindLocal("label").Set("content", "Changed")
	h.RegisterSession("", home, session.New(d))
	status = callJSON(t, h, "get_implementation_status", nil)
	totals := status["totals"].(map[string]any)
	if totals["design_ahead"] != 1.0 || totals["unlinked"] != 1.0 {
		t.Fatalf("unsaved design edit: totals %v", totals)
	}

	orig, err := os.ReadFile(home)
	if err != nil {
		t.Fatal(err)
	}
	callJSON(t, h, "ignore_implementation", args("card", map[string]any{"ignored": true}))
	callJSON(t, h, "ignore_implementation", map[string]any{"codePath": "*_test.go", "ignored": true})
	if f, _ := implementation.Load(root); len(f.Ignore.Nodes) != 1 || len(f.Ignore.Code) != 1 {
		t.Fatalf("ignore list: %+v", f.Ignore)
	}
	if err := os.WriteFile(home, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	callJSON(t, h, "ignore_implementation", args("card", map[string]any{"ignored": false}))
	if f, _ := implementation.Load(root); len(f.Ignore.Nodes) != 0 {
		t.Fatalf("a node gone from its design stayed ignored: %+v", f.Ignore.Nodes)
	}
	if err := os.WriteFile(home, orig, 0o644); err != nil { //nolint:gosec // G703: restores a fixture under t.TempDir()
		t.Fatal(err)
	}
	if _, err := h.Call("ignore_implementation", json.RawMessage(`{"ignored":true}`)); err == nil {
		t.Error("ignored without naming what")
	}

	callJSON(t, h, "unlink_implementation", args("screen", nil))
	if f, _ := implementation.Load(root); len(f.Links) != 0 {
		t.Fatalf("links after unlinking: %+v", f.Links)
	}
	if _, err := h.Call("unlink_implementation", json.RawMessage(`{"filePath":`+jsonOf(t, home)+`,"nodeId":"screen"}`)); err == nil {
		t.Error("unlinked a node without a link")
	}
}

func TestAgentIsToldAboutTrackingOnlyInTrackingProjects(t *testing.T) {
	for _, tracking := range []bool{false, true} {
		_, root, _ := trackedProject(t, tracking)
		prompt, _, err := buildAgentPrompt(TurnStart{Design: "x.ble", Project: &projects.Project{Name: "P", Path: root}, Request: "do it"})
		if err != nil {
			t.Fatal(err)
		}
		if mentions := strings.Contains(prompt, "mark_implemented"); mentions != tracking {
			t.Errorf("tracking %v: prompt mentions the tools = %v", tracking, mentions)
		}
		if got := slices.Contains(toolNames(tracking), "mark_implemented"); got != tracking {
			t.Errorf("tracking %v: allowed tools include them = %v", tracking, got)
		}
	}
}

func TestMarkImplementedLinksADesignSystemsTokens(t *testing.T) {
	h, root, home := trackedProject(t, true)
	system := ble.NewDesignSystem("Theme")
	system.AddVariable("number", 8)
	data, err := system.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	systemPath := filepath.Join(root, ".blueline", "Theme.lib.ble")
	if err := os.WriteFile(systemPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got := callJSON(t, h, "mark_implemented", map[string]any{"filePath": systemPath, "nodeId": implementation.TokensNode, "codePaths": []string{"src/App.tsx"}})
	if got["nodeName"] != "Tokens" {
		t.Errorf("mark_implemented = %v", got)
	}
	status := callJSON(t, h, "get_implementation_status", map[string]any{"filePath": systemPath})
	if !strings.Contains(jsonOf(t, status), `"in_sync":1`) {
		t.Errorf("status = %v", status)
	}
	// A design that is not a design system has no tokens to link.
	if _, err := h.Call("mark_implemented", json.RawMessage(`{"filePath":`+jsonOf(t, home)+`,"nodeId":"$/tokens","codePaths":["src/App.tsx"]}`)); err == nil {
		t.Error("linked the tokens of a design that is not a design system")
	}
}

func TestMarkImplementedItemsStampEveryNodeOrNone(t *testing.T) {
	h, root, home := trackedProject(t, true)
	item := func(node string) map[string]any {
		return map[string]any{"nodeId": node, "codePaths": []string{"src/App.tsx"}}
	}
	bad := map[string]any{"filePath": home, "items": []map[string]any{item("screen"), item("label")}}
	payload, _ := json.Marshal(bad)
	_, err := h.Call("mark_implemented", payload)
	if err == nil || !strings.Contains(err.Error(), `"label"`) {
		t.Fatalf("a bad item should fail the call and name it: %v", err)
	}
	if f, _ := implementation.Load(root); len(f.Links) != 0 {
		t.Fatalf("a failed batch stamped %+v", f.Links)
	}

	both := map[string]any{"filePath": home, "nodeId": "screen", "codePaths": []string{"src/App.tsx"}, "items": []map[string]any{item("card")}}
	payload, _ = json.Marshal(both)
	if _, err := h.Call("mark_implemented", payload); err == nil {
		t.Error("accepted items together with nodeId")
	}

	got := callJSON(t, h, "mark_implemented", map[string]any{"filePath": home, "items": []map[string]any{item("screen"), item("card")}})
	if got["marked"] != 2.0 {
		t.Errorf("result = %v", got)
	}
	if f, _ := implementation.Load(root); len(f.Links) != 2 {
		t.Fatalf("links = %+v", f.Links)
	}
}
