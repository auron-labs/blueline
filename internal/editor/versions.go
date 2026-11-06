package editor

// versions.go keeps saved versions of open documents (internal/history) and
// offers them for browsing and restoring from the editor window.

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/history"
	"penpoc/internal/pen"
)

func historyStore() (*history.Store, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return nil, err
	}
	return history.NewStore(filepath.Join(dir, "History")), nil
}

// recordVersion stores data as a version of the document saved at path.
// History is best effort: failures are logged and never interrupt editing.
func recordVersion(path string, data []byte, reason history.Reason) {
	if path == "" {
		return
	}
	store, err := historyStore()
	if err == nil {
		_, err = store.Record(path, data, reason)
	}
	if err != nil {
		log.Printf("history: record %s (%s): %v", path, reason, err)
	}
}

func recordDocumentVersion(doc *mygo.Document[*pen.Document], reason history.Reason) {
	if doc.Path() == "" {
		return
	}
	data, err := doc.Content().Bytes()
	if err != nil {
		log.Printf("history: serialize %s: %v", doc.Path(), err)
		return
	}
	recordVersion(doc.Path(), data, reason)
}

// trackVersions records a version whenever the document's file is written
// with its current content, and moves the history along when the file is
// renamed. It returns the function that stops tracking.
func trackVersions(doc *mygo.Document[*pen.Document]) (stop func()) {
	path := doc.Path()
	return doc.OnStateChange(func(st mygo.DocumentState) {
		if st.Path == "" {
			return
		}
		if st.Path != path {
			moveVersions(path, st.Path)
			path = st.Path
		}
		if st.Edited || st.Conflict || st.Deleted {
			return
		}
		recordDocumentVersion(doc, history.Autosaved)
	})
}

// moveVersions follows a renamed file. When the old file still exists the
// document was saved as a copy, and the original keeps its history.
func moveVersions(from, to string) {
	if from == "" {
		return
	}
	if _, err := os.Stat(from); err == nil {
		return
	}
	store, err := historyStore()
	if err == nil {
		err = store.Move(from, to)
	}
	if err != nil {
		log.Printf("history: move %s to %s: %v", from, to, err)
	}
}

// restoreVersion replaces the session's document with a stored version as
// one undo step.
func (s *session) restoreVersion(data []byte) error {
	version, err := pen.Parse(bytes.NewReader(data), s.doc.Dir())
	if err != nil {
		return err
	}
	version.ThemeOverride = s.doc.ThemeOverride
	s.ws.Coalesce("")
	if err := s.ws.Edit("Restore version", func(d *pen.Document) error { d.ReplaceWith(version); return nil }); err != nil {
		return err
	}
	s.refresh()
	return nil
}

// versionBrowser is the dialog listing a document's saved versions.
type versionBrowser struct {
	open     bool
	path     string
	versions []history.Version // newest first
	selected int
	preview  *ui.Bitmap
	err      string
}

func (a *editorApp) openVersionBrowser() {
	if a.doc == nil || a.doc.Path() == "" {
		return
	}
	a.showVersions(a.doc.Path())
}

func (a *editorApp) showVersions(path string) {
	b := &versionBrowser{open: true, path: path}
	a.versions = b
	store, err := historyStore()
	if err == nil {
		b.versions, err = store.List(b.path)
	}
	if err != nil {
		log.Printf("history: list %s: %v", b.path, err)
		b.err = "Versions could not be loaded."
	}
	a.selectVersion(0)
}

func (a *editorApp) selectVersion(i int) {
	b := a.versions
	b.selected, b.preview = i, nil
	if i >= len(b.versions) {
		return
	}
	data, err := a.readVersion(b.versions[i])
	var doc *pen.Document
	if err == nil {
		doc, err = pen.Parse(bytes.NewReader(data), filepath.Dir(b.path))
	}
	if err != nil {
		log.Printf("history: preview %s: %v", b.path, err)
		b.err = "This version could not be opened."
		return
	}
	b.err = ""
	b.preview = ui.NewBitmap(renderDocPreview(doc, 2*versionPreviewW, 2*versionPreviewH))
}

func (a *editorApp) readVersion(v history.Version) ([]byte, error) {
	store, err := historyStore()
	if err != nil {
		return nil, err
	}
	return store.Read(a.versions.path, v)
}

func (a *editorApp) restoreSelectedVersion() {
	b := a.versions
	if b.selected >= len(b.versions) {
		return
	}
	data, err := a.readVersion(b.versions[b.selected])
	if err == nil {
		// Keep the current content recoverable from the list.
		if current, serr := a.sess.doc.Bytes(); serr == nil {
			recordVersion(b.path, current, history.BeforeRestore)
		}
		err = a.sess.restoreVersion(data)
	}
	if err != nil {
		log.Printf("history: restore %s: %v", b.path, err)
		b.err = "This version could not be restored."
		return
	}
	b.open = false
}

const (
	versionPreviewW = 440
	versionPreviewH = 320
)

func (a *editorApp) versionBrowserView(c *ui.Context) {
	b := a.versions
	if b == nil {
		return
	}
	p := appPalette(c)
	components.Dialog(c, &b.open, components.DialogOptions{Label: "Versions"}, func(panel ui.Element) {
		panel.Width(760).Padding(24).Gap(16).Background(p.panel)
		components.Text(c, "Versions").FontSize(20).Bold()
		if len(b.versions) == 0 && b.err == "" {
			components.Text(c, "No earlier versions yet. Versions are kept as you save changes.").Wrap().TextColor(p.muted)
		}
		if len(b.versions) > 0 {
			ui.Row(c).Gap(16).Children(func() {
				ui.Scroll(c).Width(280).Height(versionPreviewH).Children(func() {
					ui.Column(c).Gap(4).FillWidth().Children(func() {
						for i, v := range b.versions {
							a.versionRow(c, i, v)
						}
					})
				})
				ui.Column(c).Width(versionPreviewW).Height(versionPreviewH).Background(ui.RGB(244, 245, 248)).
					Radius(8).Border(1, ui.RGB(210, 213, 220)).Clip().Center().Children(func() {
					if b.preview != nil {
						ui.Image(c, b.preview).Size(versionPreviewW-2, versionPreviewH-2)
					} else {
						components.Text(c, "No preview")
					}
				})
			})
		}
		if b.err != "" {
			components.Text(c, b.err).Wrap().TextColor(c.Theme().Danger)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			components.Button(c, "Close", components.ButtonSecondary).OnClick(func() { b.open = false })
			components.Button(c, "Restore this version", components.ButtonPrimary).
				Disabled(b.preview == nil).OnClick(a.restoreSelectedVersion)
		})
	})
}

func (a *editorApp) versionRow(c *ui.Context, i int, v history.Version) {
	variant := components.ButtonGhost
	if i == a.versions.selected {
		variant = components.ButtonSecondary
	}
	when := formatVersionTime(v.Time, time.Now())
	components.Button(c.Key(fmt.Sprintf("version-%d-%s", i, v.SHA256)), "", variant).FillWidth().Padding(10).
		TextAlign(ui.Start).Label(when + ", " + string(v.Reason)).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			components.Text(c, when).FontSize(13)
			components.Text(c, string(v.Reason)).FontSize(11).TextColor(appPalette(c).muted)
		})
	}).OnClick(func() { a.selectVersion(i) })
}

func formatVersionTime(t, now time.Time) string {
	t = t.Local()
	if t.Year() != now.Year() {
		return t.Format("Jan 2, 2006, 15:04")
	}
	return t.Format("Jan 2, 15:04")
}
