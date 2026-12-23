package history

import (
	"blueline/internal/ble"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// editedWorkspace makes n undo steps, each moving a frame.
func editedWorkspace(t *testing.T, n int) *ble.Workspace {
	t.Helper()
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"x": 0., "y": 0., "width": 10., "height": 10.}))
	ws := ble.NewWorkspace(doc)
	for i := range n {
		if err := ws.EditSimple(fmt.Sprintf("Move %d", i), func(d *ble.Document) { d.Find("frame").Set("x", float64(i+1)) }); err != nil {
			t.Fatal(err)
		}
	}
	return ws
}

func count(t *testing.T, dir, suffix string) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"+suffix))
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

// save writes the stack as the index named for hash, and dates the index so
// that saves made within one clock tick still order.
func save(t *testing.T, s *UndoStore, hash string, steps []ble.SavedStep, at time.Time) {
	t.Helper()
	if err := s.Save(hash, steps); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(s.dir, hash+undoIndexSuffix), at, at); err != nil {
		t.Fatal(err)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 3)
	want := ws.CommittedText()
	if err := s.Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}

	steps, err := openUndo(s.dir).Load("abc")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(string(want)), "")
	if err != nil {
		t.Fatal(err)
	}
	loaded := ble.NewWorkspace(doc)
	loaded.LoadHistory(steps)
	labels, _ := loaded.HistoryLabels()
	if !slices.Equal(labels, []string{"Move 0", "Move 1", "Move 2"}) {
		t.Fatalf("labels = %v", labels)
	}
	for range 3 {
		if !loaded.Undo() {
			t.Fatal("undo failed")
		}
	}
	if got, _ := doc.Find("frame").Get("x"); fmt.Sprint(got) != "0" {
		t.Fatalf("x = %v after undoing every step, want 0", got)
	}
}

func TestLoadWithoutAnIndexHasNoHistory(t *testing.T) {
	steps, err := openUndo(t.TempDir()).Load("missing")
	if err != nil || len(steps) != 0 {
		t.Fatalf("Load = %v, %v", steps, err)
	}
}

func TestLoadStopsAtAMissingStepFile(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 4)
	steps := ws.ExportHistory()
	if err := s.Save("abc", steps); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.stepPath(steps[1].ID)); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load("abc")
	if err != nil || len(loaded) != 2 {
		t.Fatalf("Load = %d steps, %v; want the 2 after the missing one", len(loaded), err)
	}
}

func TestSaveWritesAGrownStepAgain(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 0)
	frame := ws.Doc.Find("frame")
	ws.Coalesce("move")
	if err := ws.EditSimple("Move", func(*ble.Document) { frame.Set("x", 1.) }); err != nil {
		t.Fatal(err)
	}
	first := ws.ExportHistory()
	if err := s.Save("one", first); err != nil {
		t.Fatal(err)
	}
	ws.Coalesce("move")
	if err := ws.EditSimple("Move", func(*ble.Document) { frame.Set("y", 1.) }); err != nil {
		t.Fatal(err)
	}
	second := ws.ExportHistory()
	if first[0].ID != second[0].ID || first[0].Rev == second[0].Rev {
		t.Fatalf("a merged step must keep its ID and change its revision: %+v, %+v", first[0], second[0])
	}
	if err := s.Save("two", second); err != nil {
		t.Fatal(err)
	}
	if got := count(t, s.dir, undoStepSuffix); got != 1 {
		t.Fatalf("%d step files, want the one step", got)
	}
	steps, err := s.Load("two")
	if err != nil {
		t.Fatal(err)
	}
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"x": 1., "y": 1., "width": 10., "height": 10.}))
	loaded := ble.NewWorkspace(doc)
	loaded.LoadHistory(steps)
	undone := loaded.Undo()
	if y, _ := doc.Find("frame").Get("y"); !undone || fmt.Sprint(y) != "0" {
		t.Fatal("the rewritten step does not hold what the later edit touched")
	}
}

func TestRetentionKeepsRecentIndexesAndCollectsUnusedSteps(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 0)
	frame := ws.Doc.Find("frame")
	start := time.Now().Add(-time.Hour)
	const saves = keepUndoIndexes + 5
	var first []ble.SavedStep
	for i := range saves {
		if err := ws.EditSimple(fmt.Sprintf("Move %d", i), func(*ble.Document) { frame.Set("x", float64(i+1)) }); err != nil {
			t.Fatal(err)
		}
		steps := ws.ExportHistory()
		if i == 0 {
			first = steps
		}
		// Each saved state keeps only its newest step, so the steps of old
		// states become unused as their indexes expire.
		save(t, s, fmt.Sprintf("state%02d", i), steps[len(steps)-1:], start.Add(time.Duration(i)*time.Second))
	}
	if got := count(t, s.dir, undoIndexSuffix); got != keepUndoIndexes {
		t.Fatalf("%d indexes, want %d", got, keepUndoIndexes)
	}
	if got := count(t, s.dir, undoStepSuffix); got != saves {
		t.Fatalf("%d step files before collecting, want %d", got, saves)
	}
	if err := s.Collect(); err != nil {
		t.Fatal(err)
	}
	if got := count(t, s.dir, undoStepSuffix); got != keepUndoIndexes {
		t.Fatalf("%d step files after collecting, want %d", got, keepUndoIndexes)
	}
	if _, err := os.Stat(s.stepPath(first[0].ID)); err == nil {
		t.Fatal("the step of an expired state was kept")
	}
	if steps, err := s.Load(fmt.Sprintf("state%02d", saves-1)); err != nil || len(steps) != 1 {
		t.Fatalf("the newest state lost its history: %v, %v", steps, err)
	}
	if steps, err := s.Load("state00"); err != nil || len(steps) != 0 {
		t.Fatalf("an expired state kept its history: %v, %v", steps, err)
	}
}

func TestCollectKeepsStepsWrittenAfterBeingCollected(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 1)
	steps := ws.ExportHistory()
	if err := s.Save("one", steps); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.dir, "one"+undoIndexSuffix)); err != nil {
		t.Fatal(err)
	}
	if err := s.Collect(); err != nil {
		t.Fatal(err)
	}
	// The step was collected, so saving it again must write it again.
	if err := s.Save("two", steps); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.stepPath(steps[0].ID)); err != nil {
		t.Fatalf("a step a saved state lists is missing: %v", err)
	}
}

func TestImagesListsWhatKeptStepsReferTo(t *testing.T) {
	const name = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.png"
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("shot", "frame", map[string]any{
		"x": 0., "y": 0., "width": 10., "height": 10.,
		"fill": map[string]any{"type": "image", "url": "assets/" + name, "mode": "cover"},
	}))
	ws := ble.NewWorkspace(doc)
	if err := ws.Delete(doc.Find("shot")); err != nil {
		t.Fatal(err)
	}
	s := openUndo(t.TempDir())
	if err := s.Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}
	names, err := undoImages(s.dir)
	if err != nil || !names[name] || len(names) != 1 {
		t.Fatalf("Images = %v, %v; want %s", names, err, name)
	}
}

func TestSaveWritesStepsLoadedFromAnotherFolder(t *testing.T) {
	from := openUndo(t.TempDir())
	ws := editedWorkspace(t, 3)
	if err := from.Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}
	loaded, err := from.Load("abc")
	if err != nil {
		t.Fatal(err)
	}

	// A copy of the design: its store has written nothing, and the steps have no
	// content in memory.
	to := openUndo(t.TempDir())
	if err := to.Save("abc", loaded); err != nil {
		t.Fatal(err)
	}
	if got := count(t, to.folder(), undoStepSuffix); got != 3 {
		t.Fatalf("%d step files in the new folder, want 3", got)
	}
	if steps, err := to.Load("abc"); err != nil || len(steps) != 3 {
		t.Fatalf("Load = %d steps, %v", len(steps), err)
	}
}

func TestSaveKeepsAStepThatGrewWhenAnOlderCopyIsSavedLater(t *testing.T) {
	s := openUndo(t.TempDir())
	ws := editedWorkspace(t, 0)
	frame := ws.Doc.Find("frame")
	ws.Coalesce("move")
	if err := ws.EditSimple("Move", func(*ble.Document) { frame.Set("x", 1.) }); err != nil {
		t.Fatal(err)
	}
	older := ws.ExportHistory()
	ws.Coalesce("move")
	if err := ws.EditSimple("Move", func(*ble.Document) { frame.Set("y", 1.) }); err != nil {
		t.Fatal(err)
	}
	newer := ws.ExportHistory()
	if err := s.Save("newer", newer); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("older", older); err != nil {
		t.Fatal(err)
	}
	steps, err := s.Load("newer")
	if err != nil {
		t.Fatal(err)
	}
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"x": 1., "y": 1., "width": 10., "height": 10.}))
	loaded := ble.NewWorkspace(doc)
	loaded.LoadHistory(steps)
	undone := loaded.Undo()
	if y, _ := doc.Find("frame").Get("y"); !undone || fmt.Sprint(y) != "0" {
		t.Fatal("the step lost what the later edit touched")
	}
}

func TestMoveCarriesAnOpenUndoHistoryAlong(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "History"))
	dir := t.TempDir()
	from, to := filepath.Join(dir, "old.ble"), filepath.Join(dir, "new.ble")
	u, err := store.Undo(from)
	if err != nil {
		t.Fatal(err)
	}
	ws := editedWorkspace(t, 2)
	if err := u.Save("abc", ws.ExportHistory()); err != nil {
		t.Fatal(err)
	}
	steps, err := u.Load("abc")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Move(from, to); err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Undo(to); err != nil || moved != u {
		t.Fatalf("the undo history did not follow the design: %v", err)
	}
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"x": 2., "y": 0., "width": 10., "height": 10.}))
	loaded := ble.NewWorkspace(doc)
	loaded.LoadHistory(steps)
	if !loaded.Undo() {
		t.Fatal("a step loaded before the move cannot be read after it")
	}
}

func TestImagesSkipsUnreadableIndexes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad"+undoIndexSuffix), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := undoImages(dir)
	if err != nil || len(names) != 0 {
		t.Fatalf("Images = %v, %v", names, err)
	}
}
