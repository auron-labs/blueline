package editor

// design_codec.go reads and writes a design's file for mygo's documents, and
// keeps the undo history saved with each write (see undo_history.go).

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/getsentry/sentry-go"
)

// readDesign is DocumentsOptions.Read.
func readDesign(r io.Reader) (*ble.Document, error) {
	tx := sentry.StartTransaction(context.Background(), "read design",
		sentry.WithOpName("design.read"), sentry.WithTransactionSource(sentry.SourceTask))
	defer tx.Finish()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	// Imports resolve against the folder of the file mygo opened; the bytes
	// alone would resolve them against the working directory.
	dir := ""
	if f, ok := r.(*os.File); ok {
		dir = filepath.Dir(f.Name())
	}
	d, err := ble.Parse(bytes.NewReader(data), dir)
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	// Parsing can rewrite content, so the hash is of the bytes read, which are
	// what a save wrote.
	d.SetSourceSum(sha256.Sum256(data))
	if err := d.PrepareText(); err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	return d, nil
}

// contentHolder is the part of a mygo document that designContent uses.
type contentHolder interface {
	Content() *ble.Document
	Set(*ble.Document)
}

// designContent is the design a document opens with. mygo makes a duplicate
// from the snapshot of the original, which is a frozen text without nodes, so
// it is replaced by the design that text holds. Nothing reads the frozen
// document meanwhile: the duplicate is opened on the main thread, and every
// capture of its content runs there too.
func designContent(doc contentHolder) *ble.Document {
	content := doc.Content()
	text, frozen := content.FrozenText()
	if !frozen {
		return content
	}
	d, err := ble.Parse(bytes.NewReader(text), "")
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "designContent", "editor", fmt.Errorf("open a copy of a design: %w", err))
		return ble.NewDocument()
	}
	doc.Set(d)
	return d
}

// writeDesign is DocumentsOptions.Write. It may run on any goroutine. The
// undo history is best effort: it is logged and reported, and never fails the
// save.
func writeDesign(w io.Writer, d *ble.Document) error {
	tx := sentry.StartTransaction(context.Background(), "write design",
		sentry.WithOpName("design.write"), sentry.WithTransactionSource(sentry.SourceTask))
	defer tx.Finish()
	if err := d.Write(w); err != nil {
		return err
	}
	path, steps := d.FrozenHistory()
	text, frozen := d.FrozenText()
	if path == "" || !frozen {
		return nil
	}
	// text is the bytes Write just wrote, so what the file holds.
	store, err := history.DefaultStore()
	if err == nil {
		err = store.SaveUndo(path, text, steps)
	}
	if err != nil {
		reportUndoHistory(path, err)
	}
	return nil
}
