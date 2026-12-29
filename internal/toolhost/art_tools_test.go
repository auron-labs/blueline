package toolhost

import (
	"blueline/internal/agent"
	"blueline/internal/designfile"
	"blueline/internal/session"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSVGFilesStayInsideAnAgentTurnsProject(t *testing.T) {
	f := newDeleteFixture(t)
	testEnv(f.h).open = func(path string) (string, error) {
		doc, err := designfile.Load(path)
		if err != nil {
			return "", err
		}
		s := session.New(doc)
		s.Save = saveTo(s, path)
		f.h.RegisterSession("", path, s)
		return path, nil
	}
	token, err := f.h.beginTurnAs("", &f.project, f.design)
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string, args map[string]any) (map[string]any, error) {
		t.Helper()
		payload, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		out, err := f.h.callFrom(token, name, payload)
		result, _ := out.(map[string]any)
		return result, err
	}
	created, err := call("create_art", map[string]any{"name": "Marks"})
	if err != nil {
		t.Fatal(err)
	}
	art := created["filePath"].(string)
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="2" y="2" width="20" height="20"/></svg>`
	outside := filepath.Join(t.TempDir(), "mark.svg")
	if err := os.WriteFile(outside, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := call("import_svg", map[string]any{"filePath": art, "svgFile": outside}); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
		t.Errorf("import from outside: %v", err)
	}
	imported, err := call("import_svg", map[string]any{"filePath": art, "svg": svg})
	if err != nil {
		t.Fatal(err)
	}
	export := func(outPath string) error {
		_, err := call("export_svg", map[string]any{"filePath": art, "nodeId": imported["nodeId"], "outPath": outPath})
		return err
	}
	if err := export(filepath.Join(filepath.Dir(outside), "out.svg")); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
		t.Errorf("export outside: %v", err)
	}
	if err := export(filepath.Join(f.project.Path, "mark.txt")); err == nil {
		t.Error("exported over a file that is not SVG")
	}
	inside := filepath.Join(f.project.Path, "mark.svg")
	if err := export(inside); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(inside); err != nil || !strings.Contains(string(data), `viewBox="0 0 24 24"`) {
		t.Errorf("artboard export: %v %s", err, data)
	}
	// The result says what the file does not hold, and nothing when it holds all.
	unsupported := func() []string {
		t.Helper()
		result, err := call("export_svg", map[string]any{"filePath": art, "nodeId": imported["nodeId"], "outPath": inside})
		if err != nil {
			t.Fatal(err)
		}
		list, _ := result["unsupported"].([]string)
		return list
	}
	if got := unsupported(); len(got) != 0 {
		t.Errorf("unsupported = %q", got)
	}
	grain := fmt.Sprintf(`doc.set(%[1]q, "name", "Mark"); doc.set(%[1]q, "effect", {type: "noise"})`, imported["nodeId"])
	if _, err := call("execute", map[string]any{"filePath": art, "input": grain}); err != nil {
		t.Fatal(err)
	}
	if got := unsupported(); !slices.Equal(got, []string{"noise left out on Mark"}) {
		t.Errorf("unsupported = %q", got)
	}
}

// Placing, removing and deleting artwork must not leave a design that no
// longer opens without saying so.
func TestArtworkStaysUsableByTheDesignsPlacingIt(t *testing.T) {
	f := newDeleteFixture(t)
	testEnv(f.h).open = func(path string) (string, error) {
		doc, err := designfile.Load(path)
		if err != nil {
			return "", err
		}
		s := session.New(doc)
		s.Save = saveTo(s, path)
		f.h.RegisterSession("", path, s)
		return path, nil
	}
	f.answer = agent.AllowOnce
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		payload, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		out, err := f.h.callIn("", f.project.Path, "", name, payload)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		result, _ := out.(map[string]any)
		return result
	}
	art := call("create_art", map[string]any{"name": "Marks"})["filePath"].(string)
	call("execute", map[string]any{"filePath": art, "input": `doc.create("frame", {name:"New", width:64, height:64, x:600})`})
	placed := call("place_art", map[string]any{"filePath": f.design, "art": "Marks", "artboard": "New"})
	if note, _ := placed["note"].(string); note == "" {
		t.Errorf("an unsaved artboard was placed without saying so: %v", placed)
	}
	call("save", map[string]any{"filePath": art})
	call("save", map[string]any{"filePath": f.design})

	removed := call("execute", map[string]any{"filePath": art, "input": `doc.remove(doc.nodes().find(id => doc.find(id).name === "New"))`})
	if warnings, _ := removed["warnings"].([]string); len(warnings) != 1 {
		t.Errorf("removing a placed artboard: %v", removed)
	}
	// Nothing has read the design since it was saved, and it no longer loads.
	if _, err := f.deleteAs("", art); err == nil || !strings.Contains(err.Error(), "remove those instances first") {
		t.Fatalf("delete of placed artwork: %v", err)
	}
	call("execute", map[string]any{"filePath": f.design, "input": `doc.remove("` + placed["nodeId"].(string) + `")`})
	call("save", map[string]any{"filePath": f.design})
	if _, err := f.deleteAs("", art); err != nil {
		t.Fatalf("delete once nothing places it: %v", err)
	}
	if _, err := designfile.Load(f.design); err != nil {
		t.Fatalf("the design does not open: %v", err)
	}
}

func TestSVGFileScopeChecksTheFileOpened(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	// Lexically inside root, but the link is followed before "..".
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &toolCall{}
	if data, err := c.readSVGFile(root + "/link/../secret.svg"); err == nil {
		t.Fatalf("read %q through the link", data)
	}
}
