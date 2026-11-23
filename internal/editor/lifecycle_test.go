package editor

import (
	"blueline/internal/ble"
	"fmt"
	"sync"
	"testing"
)

func lifecycleDesign() *ble.Document {
	doc := ble.NewDocument()
	for i := range 20 {
		frame := ble.NewNode(fmt.Sprintf("frame%d", i), "frame", map[string]any{"x": 0, "y": 0, "width": 400, "height": 400})
		for j := range 20 {
			frame.AppendChild(ble.NewNode(fmt.Sprintf("text%d-%d", i, j), "text", map[string]any{"content": "Hello", "fontSize": 14}))
		}
		doc.AddChild(nil, frame)
	}
	return doc
}

// mygo calls Equal on its write goroutine with the live document when the
// design changed during a write; it must not read the document's nodes then.
func TestEqualDoesNotReadLiveDocumentWhileEditing(t *testing.T) {
	s := newCanvas(lifecycleDesign())
	trackCommittedText(s.WS)
	t.Cleanup(func() { openWorkspaces.Delete(s.WS.Doc) })
	saved := sealedSnapshot(s.Doc)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				documentsEqual(s.Doc, saved)
			}
		}
	}()
	node := s.Doc.Find("text0-0")
	for i := range 200 {
		if err := s.WS.EditSimple("move", func(*ble.Document) {
			node.Set("fontSize", 10+i)
			node.Set("content", fmt.Sprintf("Hello %d", i))
		}); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}

func TestSnapshotAndEqualFollowCommittedText(t *testing.T) {
	s := newCanvas(lifecycleDesign())
	trackCommittedText(s.WS)
	t.Cleanup(func() { openWorkspaces.Delete(s.WS.Doc) })

	saved := sealedSnapshot(s.Doc)
	want, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := saved.Bytes()
	if err != nil || string(got) != string(want) {
		t.Fatalf("frozen text differs from the design's: %v", err)
	}
	if !documentsEqual(s.Doc, saved) {
		t.Fatal("unedited design is not equal to its snapshot")
	}

	node := s.Doc.Find("text0-0")
	if err := s.WS.EditSimple("edit", func(*ble.Document) { node.Set("fontSize", 99) }); err != nil {
		t.Fatal(err)
	}
	if documentsEqual(s.Doc, saved) {
		t.Fatal("edited design is equal to the earlier snapshot")
	}
	s.WS.Undo()
	if !documentsEqual(s.Doc, saved) {
		t.Fatal("undoing back to the snapshot is not equal to it")
	}
}
