package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeletingAPlacedArtboardNamesTheDesignsUsingIt(t *testing.T) {
	root := t.TempDir()
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".blueline")
	art := filepath.Join(dir, "Logo.art.ble")
	const marks = `{"version":"1","blueline":{"schemaVersion":1,"art":{}},"children":[
	 {"id":"mark","type":"frame","width":64,"height":64},{"id":"spare","type":"frame","x":100,"width":64,"height":64}]}`
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		art:                            marks,
		filepath.Join(dir, "Home.ble"): `{"version":"1","imports":{"art":"Logo.art.ble"},"children":[{"id":"i","type":"ref","ref":"art:mark"}]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := ble.Parse(strings.NewReader(marks), dir)
	if err != nil {
		t.Fatal(err)
	}
	cv := newCanvas(doc)
	cv.sh.tools = toolhost.NewHeadlessHost(&registered[0], toolhost.RefuseToAsk)
	cv.path = func() string { return art }
	cv.AfterEdit = canvasAfterEdit(cv, func() {})
	cv.warnOfRemovedArtboards()
	remove := func(id string) {
		t.Helper()
		cv.InvalidateLayout()
		cv.Sel = []string{id}
		cv.deleteSelection()
	}
	remove("spare")
	if strings.Contains(cv.Status, "Home") {
		t.Fatalf("no design places spare: %q", cv.Status)
	}
	remove("mark")
	if !strings.Contains(cv.Status, "Home.ble will not open") {
		t.Fatalf("status = %q", cv.Status)
	}
	cv.WS.Undo()
	if strings.Contains(cv.Status, "Home.ble") {
		t.Errorf("status after putting it back = %q", cv.Status)
	}
}
