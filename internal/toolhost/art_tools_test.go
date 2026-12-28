package toolhost

import (
	"blueline/internal/designfile"
	"blueline/internal/session"
	"encoding/json"
	"os"
	"path/filepath"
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
}
