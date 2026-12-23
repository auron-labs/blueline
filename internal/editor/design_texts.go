package editor

import (
	"blueline/internal/ble"
	"bytes"
	"sync"

	"github.com/auron-labs/mygo/framework/errorreport"
)

// designTexts finds the workspace of each design open in a canvas. mygo
// hands Snapshot and Equal only the document, and Equal runs on its write
// goroutine, so a document's text is found by its identity: the document
// itself is replaced in place by edits (Document.ReplaceWith) and cannot be
// read from there.
type designTexts struct {
	workspaces sync.Map // *ble.Document -> *ble.Workspace
	// paths holds the file path of each design open in a canvas, for the
	// snapshot to say where its history is kept.
	paths sync.Map // *ble.Workspace -> string
}

func (o *designTexts) workspaceOf(d *ble.Document) (*ble.Workspace, bool) {
	ws, ok := o.workspaces.Load(d)
	if !ok {
		return nil, false
	}
	return ws.(*ble.Workspace), true
}

// trackCommittedText makes the text of the design ws edits available to
// Equal. Call it on the main thread whenever ws.Doc is replaced.
func (o *designTexts) trackCommittedText(ws *ble.Workspace) {
	ws.Commit()
	o.workspaces.Store(ws.Doc, ws)
}

// forget drops d, which was replaced or closed.
func (o *designTexts) forget(d *ble.Document) { o.workspaces.Delete(d) }

// committedText is the saved or committed text of a document mygo holds,
// without serializing it, and false when it has none. It is safe on any
// goroutine.
func (o *designTexts) committedText(d *ble.Document) ([]byte, bool) {
	if d == nil {
		return nil, false
	}
	if ws, ok := o.workspaceOf(d); ok {
		text := ws.CommittedText()
		return text, text != nil
	}
	return d.FrozenText()
}

// designBytes is the text of d as it is now. Main thread only.
func (o *designTexts) designBytes(d *ble.Document) ([]byte, error) {
	if ws, ok := o.workspaceOf(d); ok {
		return ws.Commit(), nil
	}
	return d.Bytes()
}

// documentsEqual is DocumentsOptions.Equal: serialized .ble output is
// deterministic, so equal texts mean the same design. mygo may call it off
// the main thread with the live document, so it compares committed texts and
// never serializes.
func (o *designTexts) documentsEqual(a, b *ble.Document) bool {
	if a == b {
		return true
	}
	ta, okA := o.committedText(a)
	tb, okB := o.committedText(b)
	return okA && okB && bytes.Equal(ta, tb)
}

// sealedSnapshot freezes the text of the design for writing, after sealing a
// component library, which changes the text.
func (o *designTexts) sealedSnapshot(d *ble.Document) *ble.Document {
	if _, frozen := d.FrozenText(); frozen {
		return d
	}
	if _, err := d.SealComponentLibrary(); err != nil {
		errorreport.Capture(err, "sealedSnapshot", "editor")
	}
	if ws, ok := o.workspaceOf(d); ok {
		path, _ := o.paths.Load(ws)
		name, _ := path.(string)
		return ws.Freeze(name)
	}
	return d.Clone()
}
