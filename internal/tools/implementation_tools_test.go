package tools

import (
	"context"
	"encoding/json"
	"maquette/internal/implementation"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var trackingTools = []string{"mark_implemented", "get_implementation_status", "unlink_implementation"}

// trackedProject is a project whose Home design has a screen and a nested
// layer, with one code file. The host's active project is this one.
func trackedProject(t *testing.T, tracking bool) (h *Host, root, home string) {
	t.Helper()
	root = mqt.CanonicalDocumentPath(t.TempDir())
	d := mqt.NewDocument()
	d.AddChild(nil, &mqt.Node{ID: "screen", Type: "frame", Props: map[string]any{"name": "Screen", "width": 320, "height": 200}})
	d.AddChild(d.FindLocal("screen"), &mqt.Node{ID: "label", Type: "text", Props: map[string]any{"content": "Hi"}})
	d.AddChild(nil, &mqt.Node{ID: "card", Type: "frame", Props: map[string]any{"reusable": true, "x": 400}})
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(root, ".maquette", "Home.mqt")
	for path, content := range map[string][]byte{home: data, filepath.Join(root, "src", "App.tsx"): []byte("app")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if tracking {
		if err := implementation.SetEnabled(root, true); err != nil {
			t.Fatal(err)
		}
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
		for k, v := range more {
			m[k] = v
		}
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
	links := status["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["status"] != "in_sync" || links[0].(map[string]any)["nodeName"] != "Screen" {
		t.Fatalf("status after marking: %v", status)
	}
	unlinked := status["unlinked"].([]any)
	if len(unlinked) != 1 || unlinked[0].(map[string]any)["id"] != "card" {
		t.Fatalf("unlinked: %v", unlinked)
	}

	// An open design counts with its unsaved edits.
	d, err := LoadDesign(home)
	if err != nil {
		t.Fatal(err)
	}
	d.FindLocal("label").Set("content", "Changed")
	h.RegisterSession("", home, session.New(d))
	status = callJSON(t, h, "get_implementation_status", nil)
	if got := status["links"].([]any)[0].(map[string]any)["status"]; got != "design_ahead" {
		t.Fatalf("unsaved design edit: status %v", got)
	}
	if status["unlinked"] != nil {
		t.Errorf("a project-wide status lists unlinked nodes: %v", status)
	}

	callJSON(t, h, "unlink_implementation", args("screen", nil))
	if f, _ := implementation.Load(root); len(f.Links) != 0 {
		t.Fatalf("links after unlinking: %+v", f.Links)
	}
	if _, err := h.Call("unlink_implementation", json.RawMessage(`{"filePath":`+jsonOf(t, home)+`,"nodeId":"screen"}`)); err == nil {
		t.Error("unlinked a node without a link")
	}
}

func TestMCPServerAdvertisesTrackingToolsOnlyForTrackingProjects(t *testing.T) {
	_, off, _ := trackedProject(t, false)
	_, on, _ := trackedProject(t, true)
	for root, want := range map[string]bool{"": false, off: false, on: true} {
		cs := connectMCPIn(t, shortSockPath(t), root)
		listed, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tl := range listed.Tools {
			names = append(names, tl.Name)
		}
		for _, name := range trackingTools {
			if slices.Contains(names, name) != want {
				t.Errorf("project %q: %s advertised = %v, want %v", root, name, !want, want)
			}
		}
		if !slices.Contains(names, "execute") {
			t.Errorf("project %q lacks the ordinary tools: %v", root, names)
		}
	}
}

func TestAgentIsToldAboutTrackingOnlyInTrackingProjects(t *testing.T) {
	for _, tracking := range []bool{false, true} {
		_, root, _ := trackedProject(t, tracking)
		prompt, _, err := buildAgentPrompt("x.mqt", &projects.Project{Name: "P", Path: root}, nil, nil, nil, "do it", "", "")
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
