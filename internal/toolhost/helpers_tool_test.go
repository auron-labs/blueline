package toolhost

import (
	"blueline/internal/history"
	"blueline/internal/projects"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefineHelpersRunBeforeEachExecuteOfTheSession(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, commentSession(t))
	token, err := h.beginTurn(&projects.Project{Name: "P", Path: root}, path)
	if err != nil {
		t.Fatal(err)
	}
	execute := func(input string) (any, error) {
		payload, _ := json.Marshal(map[string]string{"filePath": path, "input": input})
		return h.callFrom(token, "execute", payload)
	}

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
	if _, err := h.callFrom(token, "define_helpers", []byte(`{"name":"thrower","source":"throw new Error('nope')"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(`1`); err == nil || !strings.Contains(err.Error(), `helper "thrower"`) {
		t.Errorf("a throwing helper: %v", err)
	}
	if got := runTool(t, h, token, "define_helpers", map[string]any{"name": "thrower", "source": ""}); len(got["helpers"].([]any)) != 1 {
		t.Errorf("after removing one: %v", got)
	}

	h.EndTurn(token)
	if len(h.helpers) != 0 {
		t.Errorf("an ended turn kept its helpers: %v", h.helpers)
	}
}
