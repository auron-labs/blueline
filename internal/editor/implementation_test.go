package editor

import (
	"blueline/internal/ble"
	"blueline/internal/implementation"
	"os"
	"path/filepath"
	"testing"
)

func TestImplementationStatusFollowsDesignAndCodeChanges(t *testing.T) {
	root := ble.CanonicalDocumentPath(t.TempDir())
	design := filepath.Join(root, ".blueline", "Home.ble")
	code := filepath.Join(root, "App.tsx")
	doc := ble.NewDocument()
	doc.AddChild(nil, &ble.Node{ID: "screen", Type: "frame", Props: map[string]any{"width": 100}})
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
	if _, err := implementation.Mark(root, "Home.ble", doc.FindLocal("screen"), []string{"App.tsx"}); err != nil {
		t.Fatal(err)
	}

	var st implementationState
	status := func() implementation.Status {
		t.Helper()
		st.refresh(root, design, doc)
		return st.checks["screen"].Status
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
