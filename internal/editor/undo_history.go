package editor

// undo_history.go keeps the undo history of open designs on disk
// (internal/history), so that it survives closing a design and quitting.
// A saved state finds its history by the hash of the bytes written, so the
// history is offered only while the file is as the app left it.

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

// workspacePaths holds the file path of each design open in a canvas, for the
// snapshot to say where its history is kept.
var workspacePaths sync.Map // *ble.Workspace -> string

func reportUndoHistory(path string, err error) {
	err = fmt.Errorf("undo history of %s: %w", path, err)
	logging.ReportUnexpected(context.Background(), slog.Default(), "reportUndoHistory", "editor", err)
}

// openHistory sets up what the design's history offers when it opens. The
// version saved before opening continues a history that starts at the design;
// an undo history that comes from disk already reaches back past it.
func (s *canvas) openHistory(doc documentHandle, path string) {
	loadUndoHistory(s.WS, path)
	if s.WS.UndoDepth() == 0 {
		s.savedVersion = versionBeforeOpening(doc, s.WS.Commit())
	}
}

// loadUndoHistory makes the undo history saved for the bytes ws's design was
// read from its undo stack, and collects what no saved state needs. The
// design has no history when there is none for those bytes: when the file was
// changed outside the app, say.
func loadUndoHistory(ws *ble.Workspace, path string) {
	sum, ok := ws.Doc.SourceSum()
	if path == "" || !ok {
		return
	}
	store, err := historyStore()
	if err != nil {
		reportUndoHistory(path, err)
		return
	}
	steps, err := store.LoadUndo(path, sum)
	if err != nil {
		reportUndoHistory(path, err)
	}
	ws.LoadHistory(steps)
	collectUndoHistory(path)
}

// collectUndoHistory deletes what the saved states of the design at path no
// longer need, off the main thread. The store holds back a save in progress,
// so no step is deleted between being written and being indexed.
func collectUndoHistory(path string) {
	store, err := historyStore()
	var undo *history.UndoStore
	if err == nil {
		undo, err = store.Undo(path)
	}
	if err != nil {
		reportUndoHistory(path, err)
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("collectUndoHistory", "editor")
		if err := undo.Collect(); err != nil {
			reportUndoHistory(path, err)
		}
	}()
}

// trackUndoHistory keeps ws's snapshots saying where the design's history is,
// through renames, and collects after the design's last write when it closes.
func trackUndoHistory(ws *ble.Workspace, doc *mygo.Document[*ble.Document]) {
	path := doc.Path()
	workspacePaths.Store(ws, path)
	doc.OnStateChange(func(st mygo.DocumentState) {
		if st.Path == "" || st.Path == path {
			return
		}
		from := path
		path = st.Path
		workspacePaths.Store(ws, path)
		// A copy has no history of its own, and the save that wrote it indexed
		// the original's.
		if history.SavedAsCopy(from) {
			// Off the main thread: it reads and writes every step.
			go func() {
				defer errorreport.RecoverAndRepanicWithTags("trackUndoHistory", "editor")
				store, err := historyStore()
				if err == nil {
					err = store.CopyUndo(from, st.Path)
				}
				if err != nil {
					reportUndoHistory(st.Path, err)
				}
			}()
		}
	})
	doc.OnClosed(func() {
		workspacePaths.Delete(ws)
		if path != "" {
			collectUndoHistory(path)
		}
	})
}
