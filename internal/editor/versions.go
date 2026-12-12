package editor

// versions.go keeps saved versions of open documents (internal/history) and
// offers them for browsing and restoring from the editor window.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/undostore"
	"bytes"
	"cmp"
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
	"github.com/auron-labs/mygo/onevra/icons/lucide"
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

// recordFileVersion stores the file of the document saved at path as a version.
func recordFileVersion(path string, reason history.Reason) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the open design's own file
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "recordFileVersion", "editor", fmt.Errorf("history: read %s: %w", path, err))
		return
	}
	recordVersion(path, data, reason)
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
		newFolder := false
		if st.Path != path {
			moveVersions(path, st.Path)
			newFolder = path != "" && filepath.Dir(path) != filepath.Dir(st.Path)
			path = st.Path
		}
		if st.Edited || st.Conflict || st.Deleted {
			return
		}
		if newFolder {
			// The content names files from the old folder until it is read
			// again; the file has been rewritten already.
			recordFileVersion(st.Path, history.Autosaved)
		} else {
			recordDocumentVersion(doc, history.Autosaved)
		}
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
		// The design may move before this is read.
		v.Dir = cmp.Or(v.Dir, filepath.Dir(path))
		return &savedVersion{
			label: "Version: " + formatVersionTime(v.Time, time.Now()) + ", " + string(v.Reason),
			// The history follows the design when it is renamed.
			read: func() ([]byte, error) { return readVersion(doc.Path(), v) },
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

// versionBrowser is the popover under the header's history button. It lists the
// versions kept when it opened.
type versionBrowser struct {
	open     bool
	path     string
	versions []history.Version // newest first
	selected int
	// preview and screens describe the selected version once it has rendered.
	preview *ui.Bitmap
	screens int
	// loading is set while the selected version's preview renders.
	loading bool
	// unreadable is set when the selected version could not be rendered.
	unreadable bool
	// err is why the versions could not be listed or one restored.
	err string
}

// versionsOpen is whether the popover shows. It closes once the design is saved
// under another path, as its versions are no longer the design's.
func (a *editorApp) versionsOpen() bool {
	return a.versions != nil && a.versions.open && a.versions.path == a.doc.Path()
}

// toggleVersionBrowser opens the popover of the design's versions, or closes it.
func (a *editorApp) toggleVersionBrowser() {
	switch {
	case a.versionsOpen():
		a.versions.open = false
	case a.doc != nil && a.doc.Path() != "":
		a.showVersions(a.doc.Path())
	}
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
	if i >= len(b.versions) {
		return
	}
	b.selected, b.preview, b.screens = i, nil, 0
	b.loading, b.unreadable, b.err = true, false, ""
	path, v := b.path, b.versions[i]
	render := func() (*image.RGBA, int, error) {
		data, err := readVersion(path, v)
		if err != nil {
			return nil, 0, err
		}
		doc, err := ble.Parse(bytes.NewReader(data), filepath.Dir(path))
		if err != nil {
			return nil, 0, err
		}
		return renderDocPreview(doc, 2*versionPreviewW, 2*versionPreviewH), doc.ScreenCount(), nil
	}
	show := func(img *image.RGBA, screens int, err error) {
		if a.versions != b || b.selected != i {
			return
		}
		b.loading = false
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.selectVersion", "editor", fmt.Errorf("history: preview %s: %w", path, err))
			b.unreadable = true
			return
		}
		b.preview, b.screens = ui.NewBitmap(img), screens
	}
	// Without a window, as in view tests, there is no UI thread to post back to.
	if a.win == nil {
		show(render())
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.selectVersion", "editor")
		img, screens, err := render()
		update(a.win, func() { show(img, screens, err) })
	}()
}

// readVersion is the content of a version of the design now at path, naming its
// files from there.
func readVersion(path string, v history.Version) ([]byte, error) {
	store, err := historyStore()
	if err != nil {
		return nil, err
	}
	data, err := store.Read(path, v)
	if err != nil || v.Dir == "" {
		return data, err
	}
	return projects.RebaseDesign(data, v.Dir, filepath.Dir(path))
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
	versionPreviewW = 328
	versionPreviewH = 220
	// versionPreviewMargin is kept clear around the design in its preview.
	versionPreviewMargin = 24
)

// versionPopover shows the versions under anchor, the header's history button.
func (a *editorApp) versionPopover(anchor ui.Element) {
	// Leaving the header, as for another design, closes the popover: its list
	// would be out of date on return.
	ui.OnCleanup(func() {
		if a.versions != nil {
			a.versions.open = false
		}
	})
	open := bound(a.versionsOpen, func(v bool) {
		if a.versions != nil {
			a.versions.open = v
		}
	})
	popover(anchor, open, func(panel ui.Element) {
		p := appPalette()
		panel.Label("Versions").Style(style.Width(live(func() float32 {
			if a.versions != nil && len(a.versions.versions) == 0 {
				return 360
			}
			return 560
		})), style.Padding(0), style.Gap(0), style.Radius(8), style.Overflow(style.Clip), style.Background(p.panel), style.BorderColor(p.strong),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: style.RGBA(0, 0, 0, .5)}))
		ui.DynamicOn(live(func() *versionBrowser { return a.versions }), func(b *versionBrowser) {
			if b != nil {
				a.versionContent(b)
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 12})
}

func (a *editorApp) versionContent(b *versionBrowser) {
	p := appPalette()
	ui.Row().Style(style.Width(style.Fill), style.Padding(12, 16), style.Gap(8), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).Children(func() {
		components.Text("Versions").Style(style.FontSize(13), style.FontWeight(500), style.NoShrink(true))
		ui.Spacer().Style(style.Grow(1))
		components.Text(filepath.Base(b.path)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true), style.MinWidth(0))
	})
	switch {
	case len(b.versions) > 0:
		ui.Row().Style(style.Width(style.Fill), style.Height(372), style.Shrink(1), style.MinHeight(0)).Children(func() {
			a.versionList(b)
			a.versionDetail(b)
		})
	case b.err != "":
		versionNotice(lucide.CircleAlert(), p.danger, b.err, "")
	default:
		versionNotice(lucide.RotateCcwClock(), p.tertiary, "No earlier versions yet",
			"A version is kept each time the design autosaves, and before an agent or a restore changes it.")
	}
}

// versionNotice fills the popover when there are no versions to list.
func versionNotice(icon *ui.SVG, tint style.Color, title, detail string) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(24, 16), style.Gap(4), style.Align(style.Center)).Children(func() {
		components.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(tint))
		components.Text(title).Style(style.FontSize(13), style.FontWeight(500), style.TextAlign(style.Center))
		if detail != "" {
			components.Text(detail).Style(style.Width(260), style.FontSize(12), style.TextColor(appPalette().muted), style.TextAlign(style.Center))
		}
	})
}

func (a *editorApp) versionList(b *versionBrowser) {
	p := appPalette()
	ui.ScrollView().Style(style.Width(208), style.Height(style.Fill), style.NoShrink(true), style.Padding(8), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			now := time.Now()
			day, top := "", float32(4)
			for i, v := range b.versions {
				if next := versionDay(v.Time, now); next != day {
					day = next
					components.Text(day).Style(style.FontSize(12), style.TextColor(p.tertiary), style.Padding(top, 8, 4, 8))
					top = 8
				}
				a.versionRow(b, i, day, v)
			}
		})
	})
}

func (a *editorApp) versionRow(b *versionBrowser, i int, day string, v history.Version) {
	p := appPalette()
	selected := live(func() bool { return b.selected == i })
	clock := v.Time.Local().Format("15:04")
	components.Button("", components.ButtonGhost).Key(fmt.Sprintf("version-%d-%s", i, v.SHA256)).
		Label(day+" "+clock+", "+string(v.Reason)).
		Style(style.Width(style.Fill), style.Height(46), style.NoShrink(true), style.Padding(6, 8), style.Radius(6), style.Justify(style.Start), style.When(selected, style.Background(p.raised))).
		Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(2), style.Align(style.Start)).Children(func() {
				components.Text(clock).Style(style.FontSize(13), style.FontWeight(400), style.When(selected, style.FontWeight(500)))
				components.Text(string(v.Reason)).Style(style.FontSize(12), style.FontWeight(400), style.TextColor(p.tertiary), style.SingleLine(true))
			})
		}).OnClick(func() { a.selectVersion(i) })
}

// versionDetail shows the selected version and restores it.
func (a *editorApp) versionDetail(b *versionBrowser) {
	p := appPalette()
	selected := func() history.Version { return b.versions[b.selected] }
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(12), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(versionPreviewH), style.Radius(6), style.Overflow(style.Clip), style.Background(p.canvas), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
			ui.Show(live(func() bool { return b.loading }), func() {
				components.Spinner(components.SpinnerRing).Label("Loading preview").Style(style.Width(16), style.Height(16))
			})
			ui.Show(live(func() bool { return b.unreadable }), func() {
				components.Icon(lucide.CircleAlert()).Style(style.Width(16), style.Height(16), style.TextColor(p.danger))
				components.Text("This version could not be opened.").Style(style.FontSize(12), style.TextColor(p.muted))
			})
			ui.DynamicOn(live(func() *ui.Bitmap { return b.preview }), func(preview *ui.Bitmap) {
				if preview != nil {
					ui.Image(preview).Label("Version preview").Style(style.Width(versionPreviewW), style.Height(versionPreviewH), style.NoShrink(true))
				}
			})
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			ui.Text(live(func() string {
				t := selected().Time
				return versionDay(t, time.Now()) + ", " + t.Local().Format("15:04")
			})).Style(style.FontSize(13), style.FontWeight(500))
			ui.Text(live(func() string {
				detail := string(selected().Reason)
				switch {
				case b.loading:
					detail += " · loading preview"
				case b.preview != nil:
					detail += " · " + countNoun(b.screens, "screen")
				}
				return detail
			})).Style(style.FontSize(12), style.TextColor(p.muted))
			components.Text("Restoring keeps what you have now as a version.").Style(style.FontSize(12), style.TextColor(p.tertiary))
			ui.Show(live(func() bool { return b.err != "" }), func() {
				ui.Text(live(func() string { return b.err })).Style(style.FontSize(12), style.TextColor(p.danger))
			})
		})
		ui.Spacer().Style(style.Grow(1))
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
			components.Button("Restore this version", components.ButtonPrimary).Style(style.Height(28), style.Padding(0, 16), style.FontSize(12), style.Radius(6)).
				Disabled(live(func() bool { return b.preview == nil })).OnClick(a.restoreSelectedVersion)
		})
	})
}

// versionDay names the day of t as the version list groups it.
func versionDay(t, now time.Time) string {
	switch {
	case sameDay(t, now):
		return "Today"
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Yesterday"
	case t.Local().Year() == now.Local().Year():
		return t.Local().Format("Jan 2")
	}
	return t.Local().Format("Jan 2, 2006")
}

func formatVersionTime(t, now time.Time) string {
	t = t.Local()
	if t.Year() != now.Year() {
		return t.Format("Jan 2, 2006, 15:04")
	}
	return t.Format("Jan 2, 15:04")
}

// renderDocPreview renders d scaled into w×h device pixels, two to a unit of
// the preview, over a transparent backdrop, via a headless view so it shares
// the editor's painter.
func renderDocPreview(d *ble.Document, w, h int) *image.RGBA {
	return session.RenderOffscreen(float64(w), float64(h), style.Transparent, func(p *ui.Painter, r ui.Rect) {
		laid := d.Layout(render.Measurer{Painter: p})
		b, ok := laid.Bounds()
		if !ok || b.W <= 0 || b.H <= 0 {
			return
		}
		s := min(float64(r.W-4*versionPreviewMargin)/b.W, float64(r.H-4*versionPreviewMargin)/b.H, 1)
		tx := r.X + (r.W-float32(b.W*s))/2 - float32(b.X*s)
		ty := r.Y + (r.H-float32(b.H*s))/2 - float32(b.Y*s)
		p.Transform(ui.Scaling(float32(s), float32(s)).Then(ui.Translation(tx, ty)).Around(0, 0), func() {
			render.Draw(d, p, laid.Boxes, laid.Roots, render.Measurer{Painter: p}, render.NewImageCache(), s)
		})
	})
}
