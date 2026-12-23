//go:build harness

package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchingSystemsAppliesNothingUntilSwitch(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	tt := newTester(a.view, 1440, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v in %v", label, err, tt.Texts())
		}
	}
	saved := func() []byte {
		t.Helper()
		var out bytes.Buffer
		if err := a.cv.Doc.Write(&out); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	before, copied := saved(), filepath.Join(filepath.Dir(a.doc.Path()), "Switchboard.lib.ble")
	untouched := func() {
		t.Helper()
		if !bytes.Equal(saved(), before) {
			t.Fatal("the design changed")
		}
		if _, err := os.Stat(copied); !os.IsNotExist(err) {
			t.Fatalf("the starter look was copied: %v", err)
		}
	}

	click("Change design system")
	click("Switchboard")
	untouched()
	click("Cancel")
	if tt.HasText("Switch") {
		t.Fatalf("Cancel left the confirmation: %v", tt.Texts())
	}
	untouched()

	click("Change design system")
	click("Switchboard")
	click("Switch")
	if linked, _ := a.linkedSystem(); filepath.Base(linked) != "Switchboard.lib.ble" {
		t.Fatalf("linked system = %q", linked)
	}
	if _, err := os.Stat(copied); err != nil {
		t.Fatal(err)
	}
	if !a.cv.WS.Undo() {
		t.Fatal("nothing to undo")
	}
	if !bytes.Equal(saved(), before) {
		t.Fatal("one undo did not restore the design")
	}
}
