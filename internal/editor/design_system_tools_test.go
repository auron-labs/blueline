package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"penpoc/internal/agent"
	"penpoc/internal/history"
)

func TestCreateDesignSystemOpensItAndRefusesATakenName(t *testing.T) {
	call, root, h := projectToolsFixture(t)

	out, errText := call("create_design_system", map[string]any{"title": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := filepath.Join(root, ".pen", "Brand.lib.pen")
	if out["filePath"] != path || out["designSystem"] != "Brand" || h.sessions[path] == nil {
		t.Fatalf("created %v; sessions %v", out, h.sessions)
	}

	listed, errText := call("list_designs", nil)
	if errText != "" {
		t.Fatal(errText)
	}
	found := false
	for _, d := range listed["designSystems"].([]any) {
		found = found || d.(map[string]any)["name"] == "Brand"
	}
	if !found {
		t.Fatalf("Brand is not listed as a design system: %v", listed["designSystems"])
	}

	// The returned name attaches the system to a new design.
	if _, errText := call("create_design", map[string]any{"name": "Home", "designSystem": out["designSystem"]}); errText != "" {
		t.Fatal(errText)
	}

	for name, title := range map[string]string{
		"taken":             "Brand",
		"taken, other case": "brand",
		"existing system":   "Romlin",
		"empty":             " ",
		"path":              "../Escape",
	} {
		if _, errText := call("create_design_system", map[string]any{"title": title}); errText == "" {
			t.Errorf("%s: accepted %q", name, title)
		} else if name == "taken" && !strings.Contains(errText, "already has a design system") {
			t.Errorf("taken name error: %s", errText)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, ".pen"))
	if len(entries) != 3 { // Romlin, Brand, Home
		t.Fatalf("rejected calls left files behind: %v", entries)
	}
}

type systemDeletion struct {
	call     func(name string, args map[string]any) (map[string]any, string)
	root     string
	h        *toolHost
	system   string
	asked    []agent.Permission
	answer   agent.Decision
	versions map[string][]recordedVersion
	closed   []string
}

func newSystemDeletion(t *testing.T) *systemDeletion {
	t.Helper()
	call, root, h := projectToolsFixture(t)
	d := &systemDeletion{call: call, root: root, h: h, system: filepath.Join(root, ".pen", "Romlin.lib.pen")}
	h.mu.Lock()
	d.versions = recordVersions(h)
	h.closeDesign = func(path string) { d.closed = append(d.closed, path) }
	h.askExternal = func(p agent.Permission) (agent.Decision, error) {
		d.asked = append(d.asked, p)
		return d.answer, nil
	}
	h.mu.Unlock()
	return d
}

func TestDeleteDesignSystemListsAttachedDesignsAndKeepsThemOnAllow(t *testing.T) {
	d := newSystemDeletion(t)
	var designs []string
	for _, args := range []map[string]any{
		{"name": "Sign in", "designSystem": "Romlin"},
		{"name": "Settings", "designSystem": "Romlin"},
		{"name": "Notes"},
	} {
		out, errText := d.call("create_design", args)
		if errText != "" {
			t.Fatal(errText)
		}
		designs = append(designs, out["filePath"].(string))
	}
	before, err := os.ReadFile(designs[0])
	if err != nil {
		t.Fatal(err)
	}
	system, err := os.ReadFile(d.system)
	if err != nil {
		t.Fatal(err)
	}

	d.answer = agent.Deny
	if _, errText := d.call("delete_design_system", map[string]any{"filePath": d.system}); !strings.Contains(errText, "declined") {
		t.Fatalf("a declined deletion returned %q", errText)
	}
	if !exists(d.system) || len(d.versions[d.system]) != 0 || len(d.closed) != 0 {
		t.Fatalf("a declined deletion changed something: versions=%v closed=%v", d.versions, d.closed)
	}
	if len(d.asked) != 1 || d.asked[0].Title != "Delete design system" || d.asked[0].Kind != "delete" {
		t.Fatalf("asked %+v", d.asked)
	}
	detail := d.asked[0].Detail
	if !strings.Contains(detail, "Romlin.lib.pen") || !strings.Contains(detail, "Sign in") || !strings.Contains(detail, "Settings") || strings.Contains(detail, "Notes") {
		t.Fatalf("the question names the wrong designs: %q", detail)
	}

	d.answer = agent.AllowOnce
	out, errText := d.call("delete_design_system", map[string]any{"filePath": d.system})
	if errText != "" {
		t.Fatal(errText)
	}
	if out["deleted"] != true || len(out["attachedDesigns"].([]any)) != 2 {
		t.Fatalf("result %v", out)
	}
	if exists(d.system) {
		t.Fatal("the design system is still on disk")
	}
	if v := d.versions[d.system]; len(v) != 1 || v[0].reason != history.BeforeDelete || string(v[0].data) != string(system) {
		t.Fatalf("final version: %+v", v)
	}
	if len(d.closed) != 1 || d.closed[0] != d.system {
		t.Fatalf("closed %v", d.closed)
	}
	if after, err := os.ReadFile(designs[0]); err != nil || string(after) != string(before) {
		t.Fatalf("an attached design was rewritten (%v)", err)
	}
	for _, path := range designs {
		if !exists(path) {
			t.Errorf("%s was removed", path)
		}
	}
}

func TestDeleteDesignSystemSaysWhenNothingUsesIt(t *testing.T) {
	d := newSystemDeletion(t)
	d.answer = agent.Deny
	d.call("delete_design_system", map[string]any{"filePath": d.system})
	if len(d.asked) != 1 || !strings.Contains(d.asked[0].Detail, "No designs use it") {
		t.Fatalf("asked %+v", d.asked)
	}
}

func TestDeleteDesignSystemRejectsWithoutAsking(t *testing.T) {
	d := newSystemDeletion(t)
	d.answer = agent.AllowOnce
	plain, errText := d.call("create_design", map[string]any{"name": "Notes"})
	if errText != "" {
		t.Fatal(errText)
	}
	for name, path := range map[string]string{
		"plain design":   plain["filePath"].(string),
		"outside":        filepath.Join(t.TempDir(), ".pen", "Other.lib.pen"),
		"relative":       "Romlin.lib.pen",
		"missing system": filepath.Join(d.root, ".pen", "Ghost.lib.pen"),
	} {
		if _, errText := d.call("delete_design_system", map[string]any{"filePath": path}); errText == "" {
			t.Errorf("%s: deleted", name)
		}
	}
	// The design tool still refuses systems and points to the right tool.
	if _, errText := d.call("delete_design", map[string]any{"filePath": d.system}); !strings.Contains(errText, "delete_design_system") {
		t.Errorf("delete_design on a system: %q", errText)
	}
	if len(d.asked) != 0 || !exists(d.system) || !exists(plain["filePath"].(string)) {
		t.Fatalf("asked %v; files were removed", d.asked)
	}
}
