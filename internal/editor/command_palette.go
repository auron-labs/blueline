package editor

// command_palette.go: the search over every project and its files, opened with
// ⌘K over whatever the window shows.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	paletteRowHeight     = 44
	paletteHeadingHeight = 28
	paletteGap           = 2
	palettePadding       = 8
)

type paletteState struct {
	open   bool
	query  string
	scope  paletteScope
	chosen string // key of the row the arrows chose
	// registered are the projects, as listed when the palette last opened.
	registered []projects.Project
	// read is what each project's folder held when last read, by the project's
	// path. It is kept between openings, so the list fills at once.
	read    map[string]paletteRead
	reading int // readings still running
}

// paletteRead is what the palette reads of a project's folder.
type paletteRead struct {
	key  string // the key the sidebar knows the project by
	scan projectScan
	bare bool
}

func (w *editorWindow) openPalette() {
	w.palette.open = true
	w.palette.query, w.palette.scope, w.palette.chosen = "", paletteAll, ""
}

// loadPalette lists the registered projects, then reads each one's folder off
// the main thread.
func (w *editorWindow) loadPalette(c *ui.Context) {
	registered, err := projects.Load()
	if err != nil {
		c.Post(func() { reportError(err) })
		return
	}
	w.palette.registered = registered
	w.palette.reading++
	snapshot := slices.Clone(registered)
	// The sidebar watches its own projects, and the palette lists those from it.
	inSidebar := map[string]bool{}
	for _, p := range snapshot {
		inSidebar[p.Path] = w.space(docpath.Canonical(p.Path)) != nil
	}
	post := onContext(c)
	inBackground(post, "editorWindow.loadPalette", func() func() {
		for _, p := range snapshot {
			read := paletteRead{key: docpath.Canonical(p.Path)}
			if !inSidebar[p.Path] {
				read.scan = scanProject(p.Path)
			}
			_, read.bare = projectAvailability(p.Path)
			post(func() { w.publishPaletteRead(p.Path, read) })
		}
		return func() { w.palette.reading-- }
	})
}

// publishPaletteRead keeps a reading of the project at root, logging why it
// failed the first time it does.
func (w *editorWindow) publishPaletteRead(root string, read paletteRead) {
	failure := errors.Join(read.scan.err, read.scan.branchErr)
	before := w.palette.read[root].scan
	if failure != nil && errors.Join(before.err, before.branchErr) == nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "commandPalette", "editor", fmt.Errorf("read project %s: %w", root, failure))
	}
	if w.palette.read == nil {
		w.palette.read = map[string]paletteRead{}
	}
	w.palette.read[root] = read
}

// paletteSources are the projects and files the palette searches, as known now.
// A project in the sidebar is as the sidebar has it.
func (w *editorWindow) paletteSources() (found []paletteProject, files []paletteFile) {
	active := w.active()
	for _, p := range w.palette.registered {
		read := w.palette.read[p.Path]
		project := paletteProject{project: p, bare: read.bare}
		scan := read.scan
		var entries []navEntry
		// Registered paths have their links resolved, as the key does.
		if s := w.space(cmp.Or(read.key, p.Path)); s != nil {
			project.position, project.current = slices.Index(w.spaces, s)+1, s == active
			scan, entries = s.scan, s.entries()
		} else {
			entries = scanEntries(scan.designs)
		}
		project.branch, project.missing = scan.branch, scan.missing
		found = append(found, project)
		for _, e := range entries {
			files = append(files, paletteFile{
				project: p.Name, folder: projects.ParentFolder(e.rel), name: e.name, path: e.path, kind: e.kind,
				modified: e.modified, app: e.app, unsaved: e.app != nil && e.app.doc.State().Edited,
			})
		}
	}
	return found, files
}

// activatePaletteRow closes the palette and opens what the row names. An open
// file is shown, not opened again.
func (w *editorWindow) activatePaletteRow(r paletteRow) {
	w.palette.open = false
	switch r.kind {
	case paletteProjectRow:
		// Home's dialogs about a folder work on Home's list of projects.
		if r.project.missing || r.project.bare {
			w.dash.reload()
		}
		w.chooseProject(r.project.project, r.project.missing, r.project.bare)
	case paletteFileRow:
		if app := r.file.app; app != nil {
			w.showDesign(app.space, app, r.file.path)
			return
		}
		w.showDesignFile(r.file.path)
	case paletteHeading:
	}
}

// commandPalette is the palette's layer, shown while it is open.
func (w *editorWindow) commandPalette() {
	open := bound(func() bool { return w.palette.open }, func(v bool) { w.palette.open = v })
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Justify(style.Start), style.Padding(96, 20, 20))
		observeChanges(panel)
		w.loadPalette(ui.Current())
		p := palette
		panel.Label("Command palette").KeepFocus().Style(
			style.Width(640), style.MaxWidth(style.Fill), style.MaxHeight(style.Fill), style.MinHeight(0),
			style.Radius(12), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.strong), style.Overflow(style.Clip),
			style.Shadow(style.BoxShadow{Y: 12, Blur: 32, Color: style.RGBA(0, 0, 0, .45)}))
		panel.Children(w.paletteContent)
	})
}

func (w *editorWindow) paletteContent() {
	results := ui.NewMemoFunc(live(func() paletteResults {
		found, files := w.paletteSources()
		return searchPalette(found, files, w.palette.query, w.palette.scope)
	}), samePaletteResults)
	rows := ui.NewMemoFunc(func() []paletteRow { return results.Get().rows }, slices.Equal[[]paletteRow])
	selected := ui.NewMemo(live(func() string { return paletteSelection(rows.Get(), w.palette.chosen) }))
	var list *ui.ListElement[paletteRow, string]

	field := w.paletteQueryRow()
	choose := func(by int) {
		key := stepKey(paletteKeys(rows.Peek()), selected.Peek(), by)
		w.palette.chosen = key
		changed()
		ui.Flush()
		i := slices.IndexFunc(rows.Peek(), func(r paletteRow) bool { return r.key == key })
		if i < 0 || list == nil {
			return
		}
		// A group's first row brings its heading into view.
		if i > 0 && by < 0 && rows.Peek()[i-1].kind == paletteHeading {
			i--
		}
		list.Reveal(i, 0, paletteRowHeight)
	}
	field.OnShortcut(0, ui.KeyDown, func() { choose(1) })
	field.OnShortcut(0, ui.KeyUp, func() { choose(-1) })
	field.OnShortcut(0, ui.KeyTab, act(func() { w.setPaletteScope((w.palette.scope + 1) % paletteScopes) }))
	field.OnShortcut(ui.Shift, ui.KeyTab, act(func() { w.setPaletteScope((w.palette.scope + paletteScopes - 1) % paletteScopes) }))
	field.OnSubmit(func() {
		key := selected.Peek()
		if i := slices.IndexFunc(rows.Peek(), func(r paletteRow) bool { return r.key == key }); i >= 0 {
			w.activatePaletteRow(rows.Peek()[i])
			changed()
		}
	})

	w.paletteScopeRow(results)
	ui.Show(live(func() bool { return len(rows.Get()) == 0 }), w.paletteEmpty, func() {
		list = ui.List(rows, func(r paletteRow) string { return r.key }, func(r paletteRow, _ ui.ListRow) {
			w.paletteResultRow(r, selected, field)
		}).Label("Results").Style(style.Width(style.Fill), style.Height(live(func() float32 { return paletteListHeight(rows.Get()) })),
			style.Shrink(1), style.MinHeight(0), style.Padding(palettePadding), style.Gap(paletteGap))
		ui.Watch(live(func() string { return strconv.Itoa(int(w.palette.scope)) + w.palette.query }), func(_, _ string) {
			list.ScrollTo(0, style.Start)
		})
	})
	w.paletteFooter(rows)
}

// paletteListHeight is the height of the list showing all of rows.
func paletteListHeight(rows []paletteRow) float32 {
	height := float32(2*palettePadding + paletteGap*max(0, len(rows)-1))
	for _, r := range rows {
		if r.kind == paletteHeading {
			height += paletteHeadingHeight
			continue
		}
		height += paletteRowHeight
	}
	return height
}

func (w *editorWindow) setPaletteScope(scope paletteScope) {
	w.palette.scope, w.palette.chosen = scope, ""
}

// paletteCaption is the small grey text of the palette.
func paletteCaption(text string) ui.Element {
	return components.Text(text).Style(style.FontSize(12), style.TextColor(palette.tertiary), style.SingleLine(true), style.NoShrink(true))
}

// paletteKeycap is the outlined chip naming a key.
func paletteKeycap(key string) {
	ui.Row().Style(style.Padding(2, 6), style.Radius(4), style.BorderWidth(1), style.BorderColor(palette.strong), style.NoShrink(true)).Children(func() {
		paletteCaption(key)
	})
}

func (w *editorWindow) paletteQueryRow() *ui.TextInputElement {
	var field *ui.TextInputElement
	ui.Row().Style(style.Width(style.Fill), style.Height(52), style.NoShrink(true), style.Padding(0, 16), style.Gap(12), style.Align(style.Center)).Children(func() {
		navIcon(lucide.Search(), 16)
		text := bound(func() string { return w.palette.query }, func(v string) { w.palette.query, w.palette.chosen = v, "" })
		field = ui.TextInputBase(text).Placeholder("Search projects and files")
		field.Style(style.FontSize(18), style.Grow(1), style.MinWidth(0)).Label("Search projects and files").FocusRing(false).AutoFocus()
		paletteKeycap("esc")
	})
	return field
}

func (w *editorWindow) paletteScopeRow(results *ui.Memo[paletteResults]) {
	p := palette
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(6, 8), style.Gap(2), style.Align(style.Center), style.BorderWidth(1, 0), style.BorderColor(p.border)).Children(func() {
		for i, label := range [paletteScopes]string{"All", "Projects", "Files"} {
			scope := paletteScope(i)
			chosen := live(func() bool { return w.palette.scope == scope })
			components.Button("", components.ButtonGhost).Label(label).Selected(chosen).TabStop(false).
				Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Checked(style.Background(p.raised))).
				OnClick(act(func() { w.setPaletteScope(scope) })).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Text(label).Style(style.FontSize(13), style.TextColor(p.muted), style.When(chosen, style.TextColor(p.text), style.FontWeight(500)), style.SingleLine(true))
					ui.Text(live(func() string { return strconv.Itoa(results.Get().counts[scope]) })).Style(style.FontSize(12), style.TextColor(p.tertiary)).
						Hidden(live(func() bool { return strings.TrimSpace(w.palette.query) == "" }))
				})
			})
		}
		ui.Spacer().Style(style.Grow(1))
		paletteCaption("tab to switch").Style(style.Margin(0, 4, 0, 0))
	})
}

// paletteEmpty stands in for a list with no rows: what did not match and how to
// add a project that is not there.
func (w *editorWindow) paletteEmpty() {
	p := palette
	things := func() string {
		switch w.palette.scope {
		case paletteProjects:
			return "projects"
		case paletteFiles:
			return "files"
		case paletteAll, paletteScopes:
		}
		return "projects or files"
	}
	query := func() string { return strings.TrimSpace(w.palette.query) }
	title := func() string {
		switch {
		case w.palette.reading > 0:
			return "Searching…"
		case query() != "":
			return "No " + things() + " match “" + query() + "”"
		case w.palette.scope == paletteProjects:
			return "No open projects"
		}
		return "No recent files"
	}
	ui.Column().Style(style.Width(style.Fill), style.Padding(48, 24), style.Gap(8), style.Align(style.Center)).Children(func() {
		navIcon(lucide.SearchX(), 18)
		ui.Text(live(title)).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.text), style.TextAlign(style.Center), style.MaxWidth(style.Fill))
		ui.Text(live(func() string {
			count := "1 project"
			if n := len(w.palette.registered); n != 1 {
				count = strconv.Itoa(n) + " projects"
			}
			text := "Searched the names and folders of " + count + " on Home."
			if !inBrowser {
				text += " To add one that isn't there, use Open folder."
			}
			return text
		})).Style(style.FontSize(12), style.TextColor(p.tertiary), style.TextAlign(style.Center), style.MaxWidth(360)).
			Hidden(live(func() bool { return w.palette.reading > 0 || query() == "" }))
	})
}

func (w *editorWindow) paletteFooter(rows *ui.Memo[[]paletteRow]) {
	p := palette
	ui.Row().Style(style.Width(style.Fill), style.Height(40), style.NoShrink(true), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border)).Children(func() {
		if !inBrowser {
			components.Button("", components.ButtonGhost).Label("Open folder…").TabStop(false).Style(style.Padding(4, 8), style.Radius(6)).
				OnClick(func() {
					w.palette.open = false
					changed()
					w.addProject()
				}).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					navIcon(lucide.FolderOpen(), 14).Style(style.TextColor(p.muted))
					components.Text("Open folder…").Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
				})
			})
		}
		ui.Spacer().Style(style.Grow(1))
		ui.Row().Style(style.Gap(12), style.Padding(0, 4, 0, 0), style.NoShrink(true)).Children(func() {
			ui.Show(live(func() bool { return len(rows.Get()) > 0 }), func() {
				paletteCaption("↑↓ move")
				paletteCaption("↵ open")
			})
			paletteCaption("esc close")
		})
	})
}

func (w *editorWindow) paletteResultRow(r paletteRow, selected *ui.Memo[string], field *ui.TextInputElement) {
	p := palette
	if r.kind == paletteHeading {
		ui.Row().Style(style.Width(style.Fill), style.Height(paletteHeadingHeight), style.Padding(8, 8, 4), style.Align(style.Center)).Children(func() {
			paletteCaption(r.title)
			ui.Spacer().Style(style.Grow(1))
			paletteCaption(strconv.Itoa(r.count))
		})
		return
	}
	chosen := live(func() bool { return selected.Get() == r.key })
	label := r.project.project.Name
	if r.kind == paletteFileRow {
		label = r.file.name
	}
	row := components.Button("", components.ButtonGhost).Label(label).Selected(chosen).TabStop(false).
		Style(style.Width(style.Fill), style.Height(paletteRowHeight), style.Padding(0, 8), style.Radius(6), style.Justify(style.Start), style.TextAlign(style.Start), style.Checked(style.Background(p.raised))).
		OnClick(func() { w.activatePaletteRow(r) })
	ui.Watch(chosen, func(on, _ bool) {
		if on {
			field.ActiveDescendant(row)
		}
	})
	row.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
			if r.kind == paletteProjectRow {
				paletteProjectContent(r)
			} else {
				paletteFileContent(r)
			}
			ui.Show(chosen, func() {
				navIcon(lucide.CornerDownLeft(), 14).Style(style.TextColor(p.muted))
			})
		})
	})
}

// matchedText is one line of text with the part query matches picked out.
func matchedText(text, query string) ui.Element {
	before, match, after := splitMatch(text, query)
	return ui.Spans([]ui.Span{{Text: before}, {Text: match, Style: style.TextColor(palette.accentText)}, {Text: after}}).
		Style(style.SingleLine(true), style.MinWidth(0))
}

// paletteText is the two lines of a row beside its icon.
func paletteText(lines func()) {
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Align(style.Start)).Children(lines)
}

func paletteProjectContent(r paletteRow) {
	p := palette
	project := r.project
	projectAvatar(project.project.Name, 24, 4, 11)
	paletteText(func() {
		matchedText(project.project.Name, r.query).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.text))
		// The folder shows the match only when the name does not.
		query := r.query
		if matchesQuery(project.project.Name, query) {
			query = ""
		}
		matchedText(displayProjectPath(project.project.Path), query).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.tertiary))
	})
	if project.branch != "" {
		branchLabel(func() string { return project.branch }).Style(style.MaxWidth(200), style.NoShrink(true), style.Overflow(style.Clip))
	}
	status, color := projectStatus(project, time.Now())
	if status != "" {
		paletteCaption(status).Style(style.TextColor(color))
	}
}

// projectStatus is what a project's row says of it.
func projectStatus(p paletteProject, now time.Time) (string, style.Color) {
	quiet := palette.tertiary
	switch {
	case p.missing:
		return "Folder not found", palette.warning
	case p.bare:
		return "Not set up", palette.warning
	case p.current:
		return "Current", quiet
	case p.position > 0:
		return "Open", quiet
	case !p.project.Opened.IsZero():
		return "Opened " + openedAgo(p.project.Opened, now), quiet
	}
	return "", quiet
}

func paletteFileContent(r paletteRow) {
	p := palette
	file := r.file
	icon := lucide.LayoutTemplate()
	switch file.kind { //nolint:exhaustive // only files that are not designs differ
	case navSystem:
		icon = lucide.Palette()
	case navArt:
		icon = lucide.PenTool()
	}
	ui.Row().Style(style.Width(24), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		navIcon(icon, 16)
	})
	paletteText(func() {
		matchedText(file.name, r.query).Style(style.FontSize(13), style.TextColor(p.text))
		// The location shows the match only when the name does not.
		query := r.query
		if matchesQuery(file.name, query) {
			query = ""
		}
		places := []string{file.project}
		if file.folder != "" {
			places = append(places, strings.Split(file.folder, "/")...)
		}
		switch file.kind { //nolint:exhaustive // only files that are not designs differ
		case navSystem:
			places = append(places, "Design system")
		case navArt:
			places = append(places, "Art")
		}
		ui.Row().Style(style.MaxWidth(style.Fill), style.Gap(4), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			for i, place := range places {
				if i > 0 {
					navIcon(lucide.ChevronRight(), 10)
				}
				matchedText(place, query).Style(style.FontSize(12), style.TextColor(p.tertiary))
			}
		})
	})
	if file.unsaved {
		navDot("Unsaved changes", p.warning, func() bool { return true })
	}
	switch {
	case file.app != nil:
		paletteCaption("Open")
	case !file.modified.IsZero():
		paletteCaption("Edited " + editedAgo(file.modified, time.Now()))
	}
}
