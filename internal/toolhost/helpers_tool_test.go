package toolhost

import (
	"blueline/internal/history"
	"blueline/internal/projects"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// helperTurn begins an agent turn on a new design and returns the host, the
// turn's token and an execute call of that turn.
func helperTurn(t *testing.T) (*Host, string, func(string) (any, error)) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, commentSession(t))
	token, err := h.beginTurnAs("", &projects.Project{Name: "P", Path: root}, path)
	if err != nil {
		t.Fatal(err)
	}
	return h, token, func(input string) (any, error) {
		payload, _ := json.Marshal(map[string]string{"filePath": path, "input": input})
		return h.callFrom(token, "execute", payload)
	}
}

func TestDefineHelpersRunBeforeEachExecuteOfTheSession(t *testing.T) {
	h, token, execute := helperTurn(t)

	runTool(t, h, token, "define_helpers", map[string]any{"name": "shapes", "source": `const GAP = 8; function box(w) { return doc.create("frame", {width: w + GAP, height: 10}); }`})
	for range 2 { // each call gets the helpers with its own doc
		out, err := execute(`doc.get(box(12), "width")`)
		if err != nil {
			t.Fatal(err)
		}
		if got := out.(map[string]any)["result"]; got != 20.0 && got != int64(20) {
			t.Fatalf("helper result = %v (%T)", got, got)
		}
	}
	if _, err := h.callFrom(token, "define_helpers", []byte(`{"name":"broken","source":"function ("}`)); err == nil {
		t.Error("a helper that does not compile was accepted")
	}
	runTool(t, h, token, "define_helpers", map[string]any{"name": "extra", "source": "const EXTRA = 1"})
	if got := runTool(t, h, token, "define_helpers", map[string]any{"name": "extra", "source": ""}); len(got["helpers"].([]any)) != 1 {
		t.Errorf("after removing one: %v", got)
	}

	h.EndTurn(token)
	if len(h.helpers) != 0 {
		t.Errorf("an ended turn kept its helpers: %v", h.helpers)
	}
}

func TestDefineHelpersRunInDefinitionOrder(t *testing.T) {
	h, token, execute := helperTurn(t)

	// "theme" sorts after "pp3", which reads its constant as it loads.
	runTool(t, h, token, "define_helpers", map[string]any{"name": "theme", "source": "const C = {gap: 4}"})
	runTool(t, h, token, "define_helpers", map[string]any{"name": "pp3", "source": "const P3 = {gap: C.gap * 2}"})
	runTool(t, h, token, "define_helpers", map[string]any{"name": "theme", "source": "const C = {gap: 5}"})
	out, err := execute(`P3.gap`)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(map[string]any)["result"]; got != 10.0 && got != int64(10) {
		t.Fatalf("P3.gap = %v", got)
	}
}

func TestDefineHelpersRefusesAChangeThatFailsToLoad(t *testing.T) {
	h, token, execute := helperTurn(t)
	runTool(t, h, token, "define_helpers", map[string]any{"name": "theme", "source": "const C = {gap: 4}"})
	runTool(t, h, token, "define_helpers", map[string]any{"name": "pp3", "source": "const P3 = {gap: C.gap * 2}"})

	for _, tc := range []struct{ name, source, want string }{
		{"late", "const L = {gap: MISSING.gap}", `helper "late": ReferenceError: MISSING is not defined (line 1, column 17)`},
		{"thrower", "throw new Error('nope')", `helper "thrower": Error: nope`},
		{"theme", "const T = {}", `helper "pp3": ReferenceError: C is not defined`},
		{"theme", "", `helper "pp3": ReferenceError: C is not defined`},
	} {
		payload, _ := json.Marshal(map[string]string{"name": tc.name, "source": tc.source})
		if _, err := h.callFrom(token, "define_helpers", payload); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("define %s = %q: %v, want %s", tc.name, tc.source, err, tc.want)
		}
	}
	if _, err := execute(`P3.gap`); err != nil {
		t.Fatalf("a refused change still reached execute: %v", err)
	}

	// What doc returns depends on the design, so a helper that calls it as it
	// loads is accepted and runs against each execute call's design.
	runTool(t, h, token, "define_helpers", map[string]any{"name": "count", "source": "const COUNT = doc.nodes().length"})
	if _, err := execute(`COUNT`); err != nil {
		t.Fatal(err)
	}
}
