package editor

// versions.go keeps saved versions of open documents (internal/history) and
// offers them for browsing and restoring from the editor window.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/undostore"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func historyStore() (*history.Store, error) { return history.DefaultStore() }

// moveLegacyHistory moves the history folder from where earlier releases kept
// it, under the framework's user data folder, to the shared location.
func moveLegacyHistory() {
	legacy, err := mygo.App.Path(mygo.PathUserData)
	if err == nil {
		err = appdata.MoveHistory(filepath.Join(legacy, "History"))
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "moveLegacyHistory", "editor", fmt.Errorf("history: move to the shared folder: %w", err))
	}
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
		logging.ReportUnexpected(context.Background(), slog.Default(), "recordVersion", "editor", fmt.Errorf("history: record %s (%s): %w", path, reason, err))
	}
}

func recordDocumentVersion(doc *mygo.Document[*ble.Document], reason history.Reason) {
	if doc.Path() == "" {
		return
	}
	data, err := designBytes(doc.Content())
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "recordDocumentVersion", "editor", fmt.Errorf("history: serialize %s: %w", doc.Path(), err))
		return
	}
	recordVersion(doc.Path(), data, reason)
}

// trackVersions records a version whenever the document's file is written
// with its current content, and moves the history along when the file is
// renamed. It returns the function that stops tracking.
func trackVersions(doc *mygo.Document[*ble.Document]) (stop func()) {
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
		pruneImages(doc.Content().Dir())
	})
}

// savedVersion is a version kept in the history that a comparison can show as
// its earliest state.
type savedVersion struct {
	label string
	read  func() ([]byte, error)
}

// versionBeforeOpening is the newest version of doc kept in the history that
// differs from content, the design as it opens, so that comparisons reach past
// this session's changes; nil when there is none.
func versionBeforeOpening(doc documentHandle, content *ble.Document) *savedVersion {
	path := doc.Path()
	if path == "" {
		return nil
	}
	current, err := content.Bytes()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "versionBeforeOpening", "editor", fmt.Errorf("history: serialize %s: %w", path, err))
		return nil
	}
	store, err := historyStore()
	var versions []history.Version
	if err == nil {
		versions, err = store.List(path)
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "versionBeforeOpening", "editor", fmt.Errorf("history: list %s: %w", path, err))
		return nil
	}
	sum := sha256.Sum256(current)
	opened := hex.EncodeToString(sum[:])
	for _, v := range versions {
		if v.SHA256 == opened {
			continue
		}
		return &savedVersion{
			label: "Version: " + formatVersionTime(v.Time, time.Now()) + ", " + string(v.Reason),
			// The history follows the design when it is renamed.
			read: func() ([]byte, error) { return store.Read(doc.Path(), v) },
		}
	}
	return nil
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
		logging.ReportUnexpected(context.Background(), slog.Default(), "moveVersions", "editor", fmt.Errorf("history: move %s to %s: %w", from, to, err))
		return
	}
	// Steps already loaded from the undo history read from where it moved to.
	oldDir, err := store.UndoDir(from)
	newDir, err2 := store.UndoDir(to)
	if err == nil && err2 == nil {
		undostore.Move(oldDir, newDir)
	}
}

// restoreVersion replaces the session's document with a stored version as
// one undo step.
func (s *canvas) restoreVersion(data []byte) error {
	version, err := ble.Parse(bytes.NewReader(data), s.Doc.Dir())
	if err != nil {
		return err
	}
	version.KeepViewThemes(s.Doc)
	s.WS.Coalesce("")
	if err := s.WS.Edit("Restore version", func(d *ble.Document) error { d.ReplaceWith(version); return nil }); err != nil {
		return err
	}
	return nil
}

type versionBrowser struct {
	open     bool
	path     string
	versions []history.Version // newest first
	selected int
	preview  *ui.Bitmap
	// loading is set while the selected version's preview renders.
	loading bool
	err     string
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
		logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.showVersions", "editor", fmt.Errorf("history: list %s: %w", b.path, err))
		b.err = "Versions could not be loaded."
	}
	a.selectVersion(0)
}

// selectVersion shows version i and renders its preview in the background:
// laying out a large design takes long enough to freeze the window.
func (a *editorApp) selectVersion(i int) {
	b := a.versions
	b.selected, b.preview, b.loading = i, nil, false
	if i >= len(b.versions) {
		return
	}
	b.err, b.loading = "", true
	path, v := b.path, b.versions[i]
	render := func() (*image.RGBA, error) {
		data, err := readVersion(path, v)
		if err != nil {
			return nil, err
		}
		doc, err := ble.Parse(bytes.NewReader(data), filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		return renderDocPreview(doc, 2*versionPreviewW, 2*versionPreviewH), nil
	}
	show := func(img *image.RGBA, err error) {
		if a.versions != b || b.selected != i {
			return
		}
		b.loading = false
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.selectVersion", "editor", fmt.Errorf("history: preview %s: %w", path, err))
			b.err = "This version could not be opened."
			return
		}
		b.preview = ui.NewBitmap(img)
	}
	// Without a window, as in view tests, there is no UI thread to post back to.
	if a.win == nil {
		show(render())
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.selectVersion", "editor")
		img, err := render()
		update(a.win, func() { show(img, err) })
	}()
}

func readVersion(path string, v history.Version) ([]byte, error) {
	store, err := historyStore()
	if err != nil {
		return nil, err
	}
	return store.Read(path, v)
}

func (a *editorApp) restoreSelectedVersion() {
	b := a.versions
	if b.selected >= len(b.versions) {
		return
	}
	data, err := readVersion(b.path, b.versions[b.selected])
	if err == nil {
		// Keep the current content recoverable from the list.
		if current, serr := a.cv.Doc.Bytes(); serr == nil {
			recordVersion(b.path, current, history.BeforeRestore)
		}
		err = a.cv.restoreVersion(data)
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.restoreSelectedVersion", "editor", fmt.Errorf("history: restore %s: %w", b.path, err))
		b.err = "This version could not be restored."
		return
	}
	b.open = false
}

const (
	versionPreviewW = 440
	versionPreviewH = 320
)

func (a *editorApp) versionBrowserView() {
	p := appPalette()
	// The browser is made anew each time it opens.
	current := func() *versionBrowser {
		if b := a.versions; b != nil {
			return b
		}
		return &versionBrowser{}
	}
	open := bound(func() bool { return current().open }, func(v bool) { current().open = v })
	components.Dialog(open, components.DialogOptions{Label: "Versions"}, func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(style.Width(760), style.Padding(24), style.Gap(16), style.Background(p.panel))
		components.Text("Versions").Style(style.FontSize(20), style.FontWeight(style.Bold))
		ui.Show(live(func() bool { b := current(); return len(b.versions) == 0 && b.err == "" }), func() {
			components.Text("No earlier versions yet. Versions are kept as you save changes.").Style(style.TextColor(p.muted))
		})
		ui.Show(live(func() bool { return len(current().versions) > 0 }), func() {
			ui.Row().Style(style.Gap(16)).Children(func() {
				ui.ScrollView().Style(style.Width(280), style.Height(versionPreviewH)).Children(func() {
					ui.Column().Style(style.Gap(4), style.Width(style.Fill)).Children(func() {
						rebuilt(func() {
							for i, v := range current().versions {
								a.versionRow(i, v)
							}
						})
					})
				})
				ui.Column().Style(style.Width(versionPreviewW), style.Height(versionPreviewH), style.Background(style.RGB(244, 245, 248)), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.RGB(210, 213, 220)), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					rebuilt(func() {
						if b := current(); b.preview != nil {
							ui.Image(b.preview).Style(style.Width(versionPreviewW-2), style.Height(versionPreviewH-2))
						} else if !b.loading {
							components.Text("No preview")
						}
					})
				})
			})
		})
		ui.Show(live(func() bool { return current().err != "" }), func() {
			ui.Text(live(func() string { return current().err })).Style(style.TextColor(style.Palette.Danger))
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			components.Button("Close", components.ButtonSecondary).OnClick(func() { current().open = false })
			components.Button("Restore this version", components.ButtonPrimary).
				Disabled(live(func() bool { return current().preview == nil })).OnClick(a.restoreSelectedVersion)
		})
	})
}

func (a *editorApp) versionRow(i int, v history.Version) {
	variant := components.ButtonGhost
	if i == a.versions.selected {
		variant = components.ButtonSecondary
	}
	when := formatVersionTime(v.Time, time.Now())
	components.Button("", variant).Key(fmt.Sprintf("version-%d-%s", i, v.SHA256)).Style(style.Width(style.Fill), style.Padding(10), style.TextAlign(style.Start)).Label(when + ", " + string(v.Reason)).Children(func() {
		ui.Column().Style(style.Gap(2)).Children(func() {
			components.Text(when).Style(style.FontSize(13))
			components.Text(string(v.Reason)).Style(style.FontSize(11), style.TextColor(appPalette().muted))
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

// renderDocPreview renders d scaled into w×h device pixels, white on
// transparent, via a headless view so it shares the editor's painter.
func renderDocPreview(d *ble.Document, w, h int) *image.RGBA {
	return session.RenderOffscreen(float64(w), float64(h), style.RGB(255, 255, 255), func(p *ui.Painter, r ui.Rect) {
		laid := d.Layout(render.Measurer{Painter: p})
		b, ok := laid.Bounds()
		if !ok || b.W <= 0 || b.H <= 0 {
			return
		}
		s := min(float64(r.W-16)/b.W, float64(r.H-16)/b.H, 1)
		tx := r.X + (r.W-float32(b.W*s))/2 - float32(b.X*s)
		ty := r.Y + (r.H-float32(b.H*s))/2 - float32(b.Y*s)
		p.Transform(ui.Scaling(float32(s), float32(s)).Then(ui.Translation(tx, ty)).Around(0, 0), func() {
			render.Draw(d, p, laid.Boxes, laid.Roots, render.Measurer{Painter: p}, render.NewImageCache(), s)
		})
	})
}
