//go:build harness

package editor

// Seeded version history states for the mygo-mcp development harness.

import (
	"blueline/internal/history"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// harnessVersions builds the editor with the version history popover open in
// one state: "", "loading", "unreadable" or "empty". The versions are made up
// rather than kept in the user's history, so choosing another one cannot open
// it.
func harnessVersions(state string) func(string) (func(), func(), error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		b := &versionBrowser{open: true, path: a.doc.Path()}
		a.versions = b
		if state == "empty" {
			return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
		}
		year, month, day := time.Now().Date()
		for _, v := range []struct {
			daysAgo, hour, minute int
			reason                history.Reason
		}{
			{0, 15, 42, history.Autosaved},
			{0, 15, 20, history.BeforeAgent},
			{0, 14, 58, history.Autosaved},
			{0, 14, 19, history.BeforeRestore},
			{1, 18, 7, history.Autosaved},
			{1, 10, 47, history.BeforeAgent},
			{1, 10, 12, history.Autosaved},
			{6, 9, 30, history.Autosaved},
		} {
			b.versions = append(b.versions, history.Version{Time: time.Date(year, month, day-v.daysAgo, v.hour, v.minute, 0, 0, time.Local), Reason: v.reason})
		}
		b.selected = 1
		switch state {
		case "loading":
			b.loading = true
		case "unreadable":
			b.unreadable = true
		default:
			b.preview, b.screens = ui.NewBitmap(renderDocPreview(a.cv.Doc, a.cv.Layout(), 2*versionPreviewW, 2*versionPreviewH)), a.cv.Doc.ScreenCount()
		}
		return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
	}
}
