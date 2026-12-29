//go:build harness

package editor

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImplementationStatusFollowsDesignAndCodeChanges(t *testing.T) {
	root := docpath.Canonical(t.TempDir())
	design := filepath.Join(root, ".blueline", "Home.ble")
	code := filepath.Join(root, "App.tsx")
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("screen", "frame", map[string]any{"width": 100}))
	for path, content := range map[string]string{design: "", code: "one"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := implementation.SetEnabled(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := implementation.Mark(root, root, "Home.ble", doc.FindLocal("screen"), []string{"App.tsx"}); err != nil {
		t.Fatal(err)
	}

	var st implementationState
	status := func() implementation.Status {
		t.Helper()
		st.refresh(root, design, doc)
		return st.links.Checks["screen"].Status
	}
	if got := status(); got != implementation.InSync {
		t.Fatalf("after marking: %s", got)
	}

	// A code change shows once the poll interval has passed.
	if err := os.WriteFile(code, []byte("changed code"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != implementation.InSync {
		t.Fatalf("code change seen before the next poll: %s", got)
	}
	st.polled = st.polled.Add(-2 * implementationPoll)
	if got := status(); got != implementation.Unverified {
		t.Fatalf("after the code changed: %s", got)
	}

	// An unsaved design edit shows at once.
	doc.FindLocal("screen").Set("width", 200)
	if got := status(); got != implementation.DesignAhead {
		t.Fatalf("after a design edit: %s", got)
	}
}

func TestImplementationTabListsWhatNeedsAttention(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	root := a.nav.current.Path
	code := filepath.Join(root, "app.go")
	if err := os.WriteFile(code, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := implementation.SetEnabled(root, false); err != nil {
		t.Fatal(err)
	}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	if err := tt.Click("Implementation"); err == nil {
		t.Fatal("the Implementation tab shows in a project that does not track")
	}

	if err := implementation.SetEnabled(root, true); err != nil {
		t.Fatal(err)
	}
	screen := a.cv.Doc.FindLocal("screen")
	if _, err := implementation.Mark(root, root, harnessDesign, screen, []string{"app.go"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(code, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Nothing the person does shows the change: the editor looks for it. The
	// poll's own limit counts wall time, which the test does not wait for.
	a.implementationReport.polled = time.Time{}
	tt.Advance(2 * implementationPoll)
	if err := tt.Click("Implementation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("app.go") || !tt.HasText("need attention") {
		t.Fatalf("tab content: %v", tt.Texts())
	}

	a.cv.Sel = nil
	if err := tt.Click("Select " + screen.Name()); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.SelectionNodes(); len(got) != 1 || a.cv.DocNode(got[0]).ID != "screen" {
		t.Fatalf("selection after choosing the row: %v", got)
	}

	if err := tt.Click("Reconcile…"); err != nil {
		t.Fatal(err)
	}
	if p := a.panel(); p.skill == nil || p.skill.path != "implement.md" || p.prompt == "" || p.running {
		t.Fatalf("Reconcile left skill %+v, prompt %q", p.skill, p.prompt)
	}

	if err := implementation.SetUIPaths(root, []string{"extra"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra", "view.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.implementationReport.polled = time.Time{}
	tt.Advance(2 * implementationPoll)
	if !tt.HasText("extra/view.go") {
		t.Fatalf("undesigned file not listed: %v", tt.Texts())
	}
	for i := range maxUndesignedRows + 2 {
		if err := os.WriteFile(filepath.Join(root, "extra", fmt.Sprintf("more%02d.go", i)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.implementationReport.shown = ""
	tt = newTester(a.view, 1440, 3000)
	settle(tt)
	settle(tt)
	if !tt.HasText("Show 3 more") {
		t.Fatalf("undesigned list not capped: %v", tt.Texts())
	}
	if err := tt.Click("Show 3 more"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("Show 3 more") || !tt.HasText("extra/more21.go") {
		t.Fatalf("Show more did not expand the list: %v", tt.Texts())
	}
	if err := tt.Click("Don't track extra/view.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	settle(tt)
	if tt.HasText("extra/view.go") {
		t.Fatal("file still listed after Don't track")
	}
}
