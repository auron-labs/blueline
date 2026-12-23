package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/imagestore"
	"blueline/internal/session"
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"weak"
)

// undoDesign is a design file in a temporary project, with the app data folder
// isolated.
type undoDesign struct {
	t    *testing.T
	path string
}

func newUndoDesign(t *testing.T) *undoDesign {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := &undoDesign{t: t, path: filepath.Join(t.TempDir(), "Home.ble")}
	doc := ble.NewDocument()
	for i := range 3 {
		doc.AddChild(nil, frameNode(fmt.Sprintf("frame%d", i)))
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

// open does what the app does to open the design: mygo reads the file, and the
// canvas takes its history.
func (d *undoDesign) open() *canvas {
	d.t.Helper()
	return d.openFile(d.path)
}

// openFile opens the design from file, as when mygo reads a recovery copy.
func (d *undoDesign) openFile(file string) *canvas {
	d.t.Helper()
	f, err := os.Open(file)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := readDesign(f)
	if err != nil {
		d.t.Fatal(err)
	}
	doc.SetDir(filepath.Dir(d.path))
	s := newCanvas(doc)
	trackCommittedText(s.WS)
	workspacePaths.Store(s.WS, d.path)
	d.t.Cleanup(func() {
		openWorkspaces.Delete(s.WS.Doc)
		workspacePaths.Delete(s.WS)
	})
	loadUndoHistory(s.WS, d.path)
	return s
}

// mygo reads a design from the opened file, and its imports resolve against
// that file's folder rather than the working directory.
func TestReadDesignResolvesImportsBesideTheFile(t *testing.T) {
	f, err := os.Open(filepath.Join("../../fixtures", "imports.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := readDesign(f); err != nil {
		t.Fatal(err)
	}
}

// writeSnapshot writes a snapshot as mygo's Write does, to file.
func (d *undoDesign) writeSnapshot(snap *ble.Document, file string) {
	d.t.Helper()
	var buf bytes.Buffer
	if err := writeDesign(&buf, snap); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		d.t.Fatal(err)
	}
}

// save is an autosave: a snapshot, written to the design's file.
func (d *undoDesign) save(s *canvas) { d.writeSnapshot(sealedSnapshot(s.Doc), d.path) }

func (d *undoDesign) setX(s *canvas, id string, x float64) {
	d.t.Helper()
	n := s.Doc.Find(id)
	if err := s.WS.EditSimple("Move "+id, func(*ble.Document) { n.Set("x", x) }); err != nil {
		d.t.Fatal(err)
	}
}

func designText(t *testing.T, s *canvas) string {
	t.Helper()
	b, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUndoHistoryKeptAcrossReopening(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	states := make([]string, 0, 6)
	for i := range 6 {
		states = append(states, designText(t, s))
		d.setX(s, fmt.Sprintf("frame%d", i%3), float64(10+i))
	}
	d.save(s)

	s = d.open()
	labels, _ := s.WS.HistoryLabels()
	want := []string{"Move frame0", "Move frame1", "Move frame2", "Move frame0", "Move frame1", "Move frame2"}
	if !slices.Equal(labels, want) {
		t.Fatalf("labels after reopening = %v, want %v", labels, want)
	}
	for i, state := range slices.Backward(states) {
		if label := s.WS.UndoLabel(); label != want[i] {
			t.Fatalf("undo label = %q, want %q", label, want[i])
		}
		if !s.WS.Undo() {
			t.Fatalf("undo %d failed", i)
		}
		if got := designText(t, s); got != state {
			t.Fatalf("design after undoing step %d differs from before it", i)
		}
	}
}

func TestUndoHistoryKeepsAStepUndoneBeforeQuitting(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	d.setX(s, "frame0", 40)
	d.save(s)
	s.WS.Undo() // quit before the next save: the file still has the edit

	s = d.open()
	if !s.WS.Undo() {
		t.Fatal("the step the file still has cannot be undone")
	}
	if designText(t, s) != before {
		t.Fatal("undo did not restore the design from before the step")
	}
}

func TestUndoHistoryOfASaveIsNotChangedByLaterEdits(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	s.WS.Coalesce("move")
	d.setX(s, "frame0", 40)
	snap := sealedSnapshot(s.Doc)

	// The write runs on another goroutine while the next edit merges into the
	// step the snapshot captured.
	var wg sync.WaitGroup
	wg.Go(func() {
		d.writeSnapshot(snap, d.path)
	})
	for i := range 50 {
		s.WS.Coalesce("move")
		d.setX(s, fmt.Sprintf("frame%d", 1+i%2), float64(i))
	}
	wg.Wait()

	s = d.open()
	if labels, _ := s.WS.HistoryLabels(); !slices.Equal(labels, []string{"Move frame0"}) {
		t.Fatalf("labels = %v, want the step as the save captured it", labels)
	}
	if !s.WS.Undo() || designText(t, s) != before {
		t.Fatal("undo did not restore the design from before the step")
	}
}

func TestUndoHistoryIncludesAGestureInProgress(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	s.WS.BeginGesture()
	d.setX(s, "frame0", 5)
	d.setX(s, "frame1", 6)
	d.save(s) // autosave in the middle of a drag

	s = d.open()
	if !s.WS.Undo() || designText(t, s) != before {
		t.Fatal("the gesture was not saved as a step")
	}
}

func TestUndoHistoryIsNotOfferedWhenTheFileChanged(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	d.setX(s, "frame0", 40)
	d.save(s)

	other := ble.NewDocument()
	other.AddChild(nil, frameNode("elsewhere"))
	data, _ := other.Bytes()
	if err := os.WriteFile(d.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := d.open().WS.UndoDepth(); got != 0 {
		t.Fatalf("undo depth = %d for a file changed outside the app, want 0", got)
	}
}

func TestUndoHistoryFollowsARecoveredCopy(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	d.setX(s, "frame0", 40)
	copyPath := filepath.Join(t.TempDir(), "recovered.ble")
	d.writeSnapshot(sealedSnapshot(s.Doc), copyPath) // never saved to the design's file

	s = d.openFile(copyPath)
	if !s.WS.Undo() || designText(t, s) != before {
		t.Fatal("a recovered copy lost its history")
	}
}

func TestUndoHistoryBringsBackAnImage(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	var pngData bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.NRGBA{R: 200, A: 255})
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	url, _, err := imagestore.Store(s.Doc.Dir(), pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WS.EditSimple("Add picture", func(doc *ble.Document) {
		doc.AddChild(nil, ble.NewNode("shot", "frame", map[string]any{
			"x": 0., "y": 0., "width": 50., "height": 50.,
			"fill": map[string]any{"type": "image", "url": url, "mode": "cover"},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	d.save(s)
	if err := s.WS.Delete(s.Doc.Find("shot")); err != nil {
		t.Fatal(err)
	}
	d.save(s)
	open, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.PruneImages(filepath.Dir(d.path), open); err != nil {
		t.Fatal(err)
	}

	// Closed and reopened: the image file is still there for the undo.
	s = d.open()
	if !s.WS.Undo() || s.Doc.Find("shot") == nil {
		t.Fatal("undo did not bring back the layer")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(d.path), filepath.FromSlash(url))); err != nil {
		t.Fatalf("the image of the restored layer is gone: %v", err)
	}
}

func TestUndoHistoryFailureDoesNotFailSaving(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	store, err := historyStore()
	if err != nil {
		t.Fatal(err)
	}
	undoDir, err := store.UndoDir(d.path)
	if err != nil {
		t.Fatal(err)
	}
	// A file where the folder belongs: no step or index can be written.
	if err := os.MkdirAll(filepath.Dir(undoDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(undoDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	d.setX(s, "frame0", 40)
	d.save(s)
	want := designText(t, s)
	if got, err := os.ReadFile(d.path); err != nil || string(got) != want {
		t.Fatalf("the file was not saved: %v", err)
	}
	d.setX(s, "frame1", 41)
	if !s.WS.Undo() {
		t.Fatal("editing broke after the failure")
	}
	if got := d.open().WS.UndoDepth(); got != 0 {
		t.Fatalf("undo depth = %d for a state whose history was not written, want 0", got)
	}

	// Once the folder can be written, the next save brings the history back.
	if err := os.Remove(undoDir); err != nil {
		t.Fatal(err)
	}
	s = d.open()
	d.setX(s, "frame2", 42)
	d.save(s)
	if got := d.open().WS.UndoDepth(); got != 1 {
		t.Fatalf("undo depth = %d after the folder was writable again, want 1", got)
	}
}

func TestUndoHistoryFollowsARename(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	d.setX(s, "frame0", 40)
	d.save(s)

	renamed := filepath.Join(filepath.Dir(d.path), "Renamed.ble")
	if err := os.Rename(d.path, renamed); err != nil {
		t.Fatal(err)
	}
	moveVersions(d.path, renamed)

	d.path = renamed
	if got := d.open().WS.UndoDepth(); got != 1 {
		t.Fatalf("undo depth = %d after a rename, want 1", got)
	}
}

// fakeContent is a document mygo holds: its content, and Set to replace it.
type fakeContent struct{ content *ble.Document }

func (f *fakeContent) Content() *ble.Document { return f.content }
func (f *fakeContent) Set(d *ble.Document)    { f.content = d }

func TestDuplicateOpensAsAFullCopy(t *testing.T) {
	// mygo makes a duplicate's content from the snapshot of the original.
	s := newCanvas(lifecycleDesign())
	trackCommittedText(s.WS)
	t.Cleanup(func() { openWorkspaces.Delete(s.WS.Doc) })
	want := designText(t, s)
	doc := &fakeContent{content: sealedSnapshot(s.Doc)}

	copied := newCanvas(designContent(doc))
	trackCommittedText(copied.WS)
	t.Cleanup(func() { openWorkspaces.Delete(copied.WS.Doc) })
	// What the copy saves and backs up is what its workspace has committed.
	if got := string(copied.WS.Commit()); got != want || len(copied.Doc.Children) == 0 {
		t.Fatalf("the copy differs from the design: %d bytes, %d layers, want %d bytes", len(got), len(copied.Doc.Children), len(want))
	}
	if doc.content != copied.Doc {
		t.Fatal("mygo was not given the parsed design to hold")
	}
	if got := sealedSnapshot(doc.content); got == nil {
		t.Fatal("no snapshot of the copy")
	} else if b, _ := got.Bytes(); string(b) != want {
		t.Fatal("a snapshot of the copy does not write the design")
	}
}

func TestReadDesignDoesNotKeepTheDocument(t *testing.T) {
	data, err := ble.NewDocument().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	ref := func() weak.Pointer[ble.Document] {
		d, err := readDesign(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if sum, ok := d.SourceSum(); !ok || sum != sha256.Sum256(data) {
			t.Fatal("the read design does not carry the hash of its bytes")
		}
		return weak.Make(d)
	}()
	runtime.GC()
	if ref.Value() != nil {
		t.Fatal("a design that was read and never opened is still held")
	}
}

func (d *undoDesign) rename(s *canvas, name string) {
	d.t.Helper()
	renamed := filepath.Join(filepath.Dir(d.path), name)
	if err := os.Rename(d.path, renamed); err != nil {
		d.t.Fatal(err)
	}
	moveVersions(d.path, renamed)
	d.path = renamed
	workspacePaths.Store(s.WS, renamed)
}

func (d *undoDesign) undoAll(s *canvas, steps int, states []string) {
	d.t.Helper()
	if got := s.WS.UndoDepth(); got != steps {
		d.t.Fatalf("undo depth = %d, want %d", got, steps)
	}
	for i := steps - 1; i >= 0; i-- {
		if !s.WS.Undo() {
			d.t.Fatalf("undo of step %d failed", i)
		}
		if designText(d.t, s) != states[i] {
			d.t.Fatalf("design after undoing step %d differs from before it", i)
		}
	}
}

func TestUndoHistoryLoadedFromDiskSurvivesARename(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	states := make([]string, 0, 3)
	states = append(states, designText(t, s))
	d.setX(s, "frame0", 10)
	states = append(states, designText(t, s))
	d.setX(s, "frame1", 11)
	d.save(s)

	s = d.open() // its steps are read when undo reaches them
	d.rename(s, "Renamed.ble")
	states = append(states, designText(t, s))
	d.setX(s, "frame2", 12)
	d.save(s)

	d.undoAll(d.open(), 3, states)
}

func TestUndoHistoryLoadedFromDiskReachesTheRenamedFile(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	d.setX(s, "frame0", 10)
	d.save(s)

	s = d.open()
	d.rename(s, "Renamed.ble")
	if !s.WS.Undo() || designText(t, s) != before {
		t.Fatal("undo after a rename did not reach the history")
	}
}

func TestUndoHistoryFollowsSaveAs(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	states := make([]string, 0, 2)
	states = append(states, designText(t, s))
	d.setX(s, "frame0", 10)
	d.save(s)

	s = d.open()
	// Save As writes the copy from a snapshot that names the original, and the
	// original stays where it is.
	copyPath := filepath.Join(filepath.Dir(d.path), "Copy.ble")
	d.writeSnapshot(sealedSnapshot(s.Doc), copyPath)
	store, err := historyStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CopyUndo(d.path, copyPath); err != nil {
		t.Fatal(err)
	}
	original := d.path
	d.path = copyPath
	workspacePaths.Store(s.WS, copyPath)
	if got := d.open().WS.UndoDepth(); got != 1 {
		t.Fatalf("the copy has %d undo steps as it is saved, want 1", got)
	}

	states = append(states, designText(t, s))
	d.setX(s, "frame1", 11)
	d.save(s)
	d.undoAll(d.open(), 2, states)

	d.path = original
	if got := d.open().WS.UndoDepth(); got != 1 {
		t.Fatalf("the original has %d undo steps, want 1", got)
	}
}

func TestUndoHistoryIgnoresAnOlderCaptureWrittenLater(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	before := designText(t, s)
	s.WS.Coalesce("move")
	d.setX(s, "frame0", 10)
	older := sealedSnapshot(s.Doc)
	s.WS.Coalesce("move")
	d.setX(s, "frame1", 11)
	newer := sealedSnapshot(s.Doc)

	// mygo can write two captures in the opposite order to taking them.
	newerFile := filepath.Join(filepath.Dir(d.path), "newer.ble")
	d.writeSnapshot(newer, newerFile)
	d.writeSnapshot(older, filepath.Join(filepath.Dir(d.path), "older.ble"))

	s = d.openFile(newerFile)
	if !s.WS.Undo() || designText(t, s) != before {
		t.Fatal("undo after reopening gives a state that never existed")
	}
}

func TestCompareBeforeDoesNotJumpForwardWithSavedHistory(t *testing.T) {
	d := newUndoDesign(t)
	s := d.open()
	d.setX(s, "frame0", 10)
	d.save(s)
	// A version that differs from the design as it opens.
	recordVersion(d.path, []byte(`{"version":"1","children":[]}`), history.Autosaved)

	s = d.open()
	s.openHistory(pathDocument{d.path}, d.path)
	if s.savedVersion != nil {
		t.Fatal("the version before opening continues a history that came from disk")
	}
	if got := s.compareSteps(); got != 1 {
		t.Fatalf("compareSteps = %d, want the undo history's 1", got)
	}

	// Without history from disk, it still continues the history.
	if err := os.WriteFile(d.path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := newCanvas(ble.NewDocument())
	fresh.openHistory(pathDocument{d.path}, d.path)
	if fresh.savedVersion == nil {
		t.Fatal("no version before opening without a history")
	}
}
