package ble

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil { //nolint:gosec // G703: test helper writes into t.TempDir()
		t.Fatal(err)
	}
}

// scriptDesign is the romlin design, attached to its design system, in a
// temporary folder with a script node running scripts/<name>.ts.
func scriptDesign(t *testing.T, files map[string]string) (*Document, *Node, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"romlin.ble", "romlin.lib.ble"} {
		src, err := os.ReadFile(filepath.Join("../../fixtures", name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, name), string(src))
	}
	for name, content := range files {
		writeFile(t, filepath.Join(dir, name), content)
	}
	f, err := os.Open(filepath.Join(dir, "romlin.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	d, err := Parse(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{Type: "script", ID: "gen", props: map[string]any{"width": 200.0, "height": 100.0, "scriptUri": "./scripts/main.ts"}}
	d.AddChild(nil, n)
	return d, n, dir
}

func TestScriptBindsToTheDesignSystem(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, token, component } from "blueline";
export default defineScript({
  generate() {
    return { children: [
      { type: "rectangle", width: 10, height: 10, fill: token("color.ink") },
      { type: "ref", ref: component("game-card") },
      { type: "rectangle", fill: token("palette.accent") },
    ] };
  },
});`})
	r := d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := r.Children[0].Value("fill"); got != "$romlin:color.ink" {
		t.Errorf("system token = %v, want a reference to the system", got)
	}
	if got := r.Children[1].RefID(); got != "romlin:game-card" {
		t.Errorf("component = %q", got)
	}
	if got := r.Children[2].Value("fill"); got != "$romlin:palette.accent" {
		t.Errorf("token = %v", got)
	}

	laid := d.Layout(EstimateMeasurer{})
	var script *Expanded
	for _, root := range laid.Roots {
		if root.Node == n {
			script = root
		}
	}
	rect, card := script.Children[0], script.Children[1]
	if fill, _ := d.EvalStr(rect.Node, "fill", d.NodeTheme(n)); fill != "#F4F0FA" {
		t.Errorf("generated fill resolves to %q, want the system's value", fill)
	}
	if len(card.Children) == 0 {
		t.Error("the generated instance did not expand to the system's component")
	}
}

func TestScriptUnknownTokenSuggestsNames(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, token } from "blueline";
export default defineScript({
  generate() {
    return { children: [{ type: "rectangle", fill: token("color.inc") }] };
  },
});`})
	err := d.RunScript(n, EstimateMeasurer{}).Err
	if err == nil || !strings.Contains(err.Error(), `unknown token "color.inc"; similar: color.ink`) {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "scripts/main.ts:5:52: unknown token") {
		t.Errorf("error does not name the script line: %v", err)
	}
}

func TestScriptJSONImportRerunsWhenTheDataChanges(t *testing.T) {
	d, n, dir := scriptDesign(t, map[string]string{
		"data/rows.json": `[{"name":"Ada"},{"name":"Lin"}]`,
		"scripts/main.ts": `
import { defineScript } from "blueline";
import rows from "../data/rows.json";
export default defineScript({
  generate() {
    return { children: rows.map((r, i) => ({ type: "text", content: r.name, y: i * 20 })) };
  },
});`,
	})
	r := d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil || len(r.Children) != 2 || r.Children[1].Str("content") != "Lin" {
		t.Fatalf("first run = %+v, err %v", r.Children, r.Err)
	}
	if !r.Uses(filepath.Join(dir, "data", "rows.json")) {
		t.Errorf("module graph = %v", r.Files)
	}
	if d.RunScript(n, EstimateMeasurer{}) != r {
		t.Error("an unchanged script ran again")
	}
	data := filepath.Join(dir, "data", "rows.json")
	writeFile(t, data, `[{"name":"Kai"}]`)
	if err := os.Chtimes(data, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r = d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil || len(r.Children) != 1 || r.Children[0].Str("content") != "Kai" {
		t.Fatalf("after the data changed: %+v, err %v", r.Children, r.Err)
	}
}

func TestScriptRerunsWhenTheSystemChanges(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, token } from "blueline";
export default defineScript({
  generate() { return { children: [{ type: "rectangle", fill: token("local.fill") }] }; },
});`})
	if r := d.RunScript(n, EstimateMeasurer{}); r.Err == nil {
		t.Fatal("token should not exist yet")
	}
	d.Variables["local.fill"] = &Variable{Type: "color", Value: "#ff0000"}
	r := d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil || r.Children[0].Value("fill") != "$local.fill" {
		t.Fatalf("after adding the variable: %v, err %v", r.Children, r.Err)
	}
}

func TestScriptImportsStayInsideTheDesignFolder(t *testing.T) {
	for name, spec := range map[string]string{
		"outside the folder": "../../secret.json",
		"absolute":           "/etc/passwd.json",
		"a bare module":      "lodash",
		"another extension":  "./notes.txt",
	} {
		t.Run(name, func(t *testing.T) {
			d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import x from "` + spec + `";
export default { generate() { return { children: [{ type: "text", content: String(x) }] }; } };`})
			if err := d.RunScript(n, EstimateMeasurer{}).Err; err == nil || !strings.Contains(err.Error(), "scripts/main.ts:2") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestScriptRequiresTypeScript(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.js": `export default { generate() { return { children: [] }; } };`})
	n.Set("scriptUri", "./scripts/main.js")
	if err := d.RunScript(n, EstimateMeasurer{}).Err; err == nil || !strings.Contains(err.Error(), ".ts") {
		t.Fatalf("error = %v", err)
	}
}

func TestScriptMeasureTextAndLogs(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, measureText } from "blueline";
export default defineScript({
  inputs: { text: { type: "string", default: "hello" } },
  generate(ctx) {
    const m = measureText(ctx.inputs.text, { fontSize: 20 }, 40);
    console.log("lines", m.lineCount);
    return { children: [{ type: "rectangle", width: m.width, height: m.height }] };
  },
});`})
	r := d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Inputs) != 1 || r.Inputs[0].Def != "hello" {
		t.Errorf("inputs = %+v", r.Inputs)
	}
	if len(r.Logs) != 1 || !strings.HasPrefix(r.Logs[0], "lines ") {
		t.Errorf("logs = %v", r.Logs)
	}
	if w := r.Children[0].NumOr("width", 0); w != 40 {
		t.Errorf("measured width = %v, want the wrap width", w)
	}
}

func TestScriptIconNameIsValidatedWithoutLoading(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, icon } from "blueline";
export default defineScript({
  generate() {
    return { children: [{ type: "icon", icon: icon("home", "mdi"), library: "mdi", width: 24, height: 24 }] };
  },
});`})
	r := d.RunScript(n, EstimateMeasurer{})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := r.Children[0].Str("icon"); got != "home" {
		t.Errorf("icon = %q", got)
	}
}

func TestScriptRejectsMalformedIconName(t *testing.T) {
	d, n, _ := scriptDesign(t, map[string]string{"scripts/main.ts": `
import { defineScript, icon } from "blueline";
export default defineScript({
  generate() {
    return { children: [{ type: "icon", icon: icon("Home", "mdi"), width: 24, height: 24 }] };
  },
});`})
	err := d.RunScript(n, EstimateMeasurer{}).Err
	if err == nil || !strings.Contains(err.Error(), "not an Iconify icon name") {
		t.Fatalf("error = %v", err)
	}
}

func TestScriptsOfADesignInAFolderReadTheProjectsFiles(t *testing.T) {
	project := filepath.Join(t.TempDir(), ".blueline")
	writeFile(t, filepath.Join(project, "scripts", "main.ts"), `import rows from "../data/rows.json";
export default { generate() { return { children: rows }; } };`)
	writeFile(t, filepath.Join(project, "data", "rows.json"), `[{"type":"frame","id":"row","width":10,"height":10}]`)
	d := NewDocument()
	d.SetDir(filepath.Join(project, "mobile"))
	n := &Node{Type: "script", ID: "gen", props: map[string]any{"width": 200.0, "height": 100.0, "scriptUri": "../scripts/main.ts"}}
	d.AddChild(nil, n)
	if run := d.RunScript(n, EstimateMeasurer{}); run.Err != nil || len(run.Children) != 1 {
		t.Fatalf("run: %d children, %v", len(run.Children), run.Err)
	}
}

func TestScriptTypesDeclareTheModuleFunctions(t *testing.T) {
	if strings.Contains(ScriptTypes, scriptFunctionsMarker) {
		t.Fatal("blueline.d.ts still holds the marker the declarations replace")
	}
	for _, f := range scriptFunctions {
		if !strings.Contains(ScriptTypes, "export function "+f.name+"(") {
			t.Errorf("blueline.d.ts does not declare %s", f.name)
		}
	}
}
