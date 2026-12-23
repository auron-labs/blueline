package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rowsScript = `
import { defineScript, token } from "blueline";
import rows from "../data/rows.json";
export default defineScript({
  generate() {
    return { children: rows.map((r, i) => ({ type: "text", content: r.name, y: i * 20, fill: token("color.ink") })) };
  },
});`

func scriptFilesFixture(t *testing.T) (call func(string, map[string]any) (map[string]any, string), root, design string) {
	t.Helper()
	call, root, _ = projectToolsFixture(t)
	system, err := designfile.Load(filepath.Join(root, ".blueline", "Romlin.lib.ble"))
	if err != nil {
		t.Fatal(err)
	}
	system.Variables = map[string]*ble.Variable{"color.ink": {Type: "color", Value: "#111111"}}
	if _, err := designfile.Write(filepath.Join(root, ".blueline", "Romlin.lib.ble"), system); err != nil {
		t.Fatal(err)
	}
	created, errText := call("create_design", map[string]any{"name": "Rows", "designSystem": "romlin"})
	if errText != "" {
		t.Fatal(errText)
	}
	design = created["filePath"].(string)
	if _, errText := call("execute", map[string]any{"filePath": design, "input": `doc.create("script", {id: "rows", scriptUri: "./scripts/rows.ts", width: 200, height: 100})`}); errText != "" {
		t.Fatal(errText)
	}
	return call, root, design
}

func TestWriteProjectFileRunsTheScriptsThatUseIt(t *testing.T) {
	call, root, design := scriptFilesFixture(t)
	write := func(path, content string) (map[string]any, string) {
		return call("write_project_file", map[string]any{"path": path, "content": content})
	}

	// The script exists before its data: the node reports the missing file.
	out, errText := write("scripts/rows.ts", rowsScript)
	if errText != "" {
		t.Fatal(errText)
	}
	used := out["usedBy"].([]any)
	if len(used) != 1 || used[0].(map[string]any)["nodeId"] != "rows" || used[0].(map[string]any)["filePath"] != design || used[0].(map[string]any)["error"] == nil {
		t.Fatalf("usedBy = %v", used)
	}

	out, errText = write("data/rows.json", `[{"name":"Ada"},{"name":"Lin"}]`)
	if errText != "" {
		t.Fatal(errText)
	}
	used = out["usedBy"].([]any)
	if len(used) != 1 || used[0].(map[string]any)["children"] != 2.0 || used[0].(map[string]any)["error"] != nil {
		t.Fatalf("usedBy after the data = %v", used)
	}

	// Writing a script also writes the files that let tsc check it.
	for _, f := range []string{"types/blueline.d.ts", "types/project.d.ts", "tsconfig.json"} {
		if _, err := os.Stat(filepath.Join(root, ".blueline", f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	project, _ := os.ReadFile(filepath.Join(root, ".blueline", "types", "project.d.ts"))
	if !strings.Contains(string(project), `"color.ink"`) {
		t.Errorf("project.d.ts does not list the system's tokens:\n%s", project)
	}

	// A change that breaks the script is reported with its position.
	if _, errText = write("data/rows.json", `[{"name":"Ada"}]`); errText != "" {
		t.Fatal(errText)
	}
	out, errText = write("scripts/rows.ts", strings.Replace(rowsScript, `token("color.ink")`, `token("color.nk")`, 1))
	if errText != "" {
		t.Fatal(errText)
	}
	used = out["usedBy"].([]any)
	if msg, _ := used[0].(map[string]any)["error"].(string); !strings.Contains(msg, "scripts/rows.ts:6") || !strings.Contains(msg, "color.ink") {
		t.Fatalf("usedBy error = %q", msg)
	}

	checked, errText := call("check_design", map[string]any{"filePath": design})
	if errText != "" {
		t.Fatal(errText)
	}
	found := false
	for _, f := range checked["findings"].([]any) {
		if f.(map[string]any)["kind"] == "script-error" && strings.Contains(f.(map[string]any)["problem"].(string), "scripts/rows.ts") {
			found = true
		}
	}
	if !found {
		t.Errorf("check_design findings = %v", checked["findings"])
	}
	executed, errText := call("execute", map[string]any{"filePath": design, "input": `return {ok: true}`})
	if errText != "" {
		t.Fatal(errText)
	}
	if errs, _ := executed["scriptErrors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["nodeId"] != "rows" {
		t.Errorf("execute result = %v", executed)
	}

	out, errText = call("delete_project_file", map[string]any{"path": "data/rows.json"})
	if errText != "" {
		t.Fatal(errText)
	}
	if _, err := os.Stat(filepath.Join(root, ".blueline", "data", "rows.json")); !os.IsNotExist(err) {
		t.Errorf("file still there: %v", err)
	}
	if used = out["usedBy"].([]any); len(used) != 1 {
		t.Errorf("delete usedBy = %v", used)
	}
}

func TestWriteProjectFileRefusesWhatItShouldNot(t *testing.T) {
	call, root, _ := scriptFilesFixture(t)
	for _, path := range []string{"", "../escape.ts", "scripts/../../escape.ts", "/abs/scripts/x.ts", "scripts/x.js", "data/x.ts", "x.ts", "scripts/.ts/", "types/blueline.d.ts", `scripts\x.ts`, "scripts//x.ts"} {
		if _, errText := call("write_project_file", map[string]any{"path": path, "content": "export {};"}); errText == "" {
			t.Errorf("path %q was accepted", path)
		}
	}
	for path, content := range map[string]string{
		"scripts/bad.ts":  "export default {",
		"scripts/enum.ts": "enum A { B }",
		"data/bad.json":   `{"a": }`,
	} {
		_, errText := call("write_project_file", map[string]any{"path": path, "content": content})
		if !strings.Contains(errText, path+":") {
			t.Errorf("%s: error %q does not name the file and position", path, errText)
		}
		if _, err := os.Stat(filepath.Join(root, ".blueline", filepath.FromSlash(path))); err == nil {
			t.Errorf("%s was written despite the error", path)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".blueline", "scripts")); err == nil {
		t.Error("a failed write created the scripts folder")
	}
}
