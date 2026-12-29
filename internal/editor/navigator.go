package editor

// navigator.go: the sidebar down the window's left edge: the way home, the
// window's projects and their designs, and Settings.

import (
	"blueline/internal/textfmt"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

var navigatorSize = panelSize{def: 256, min: 200, max: 480}

const navRowHeight = 28

// navigatorState is the sidebar's state that is not saved.
type navigatorState struct {
	renaming   string // file of the design being renamed
	renameName string
	// renameInHeader tells that the header asked to rename, so the field opens
	// below it rather than below the design's row.
	renameInHeader bool
	deleting       string // file of the design the delete confirmation is about
	reveal         string // key of the row the tree is to scroll into view
	query          string // what the search field holds
	cursor         string // key of the search result the arrows chose
	focused        string // key of the row last used, until something else is
	focusedOn      windowPage
	folderName     string // what the folder name field holds
	// naming is the folder name field that is open, below the row at key: it
	// renames that row's folder, or makes one inside it.
	naming struct {
		key    string
		create bool
	}
	// deletingFolder is the folder the delete confirmation is about, space
	// nil while none is.
	deletingFolder struct {
		space      *workspace
		folder     string
		dependents []string // the designs deleting it would break
	}
}

// search is the query the tree is filtered by.
func (n *navigatorState) search() string { return strings.TrimSpace(n.query) }

func (p *prefs) navigatorShown() bool { return !p.NavigatorCollapsed }

func (p *prefs) setNavigatorShown(shown bool) {
	p.NavigatorCollapsed = !shown
	p.save()
}

// rowExpanded reports whether the project or folder row at key is open, as the
// person left it, else byDefault.
func (p *prefs) rowExpanded(key string, byDefault bool) bool {
	if open, ok := p.NavigatorRows[key]; ok {
		return open
	}
	return byDefault
}

// setRowsExpanded opens or folds rows, and saves that.
func (p *prefs) setRowsExpanded(open bool, keys ...string) {
	if p.NavigatorRows == nil {
		p.NavigatorRows = map[string]bool{}
	}
	for _, key := range keys {
		p.NavigatorRows[key] = open
	}
	p.save()
}

// revealInSidebar shows the sidebar with the row of folder in the project at
// root, "" for the project's own row, in view and the rows above it open.
func (w *editorWindow) revealInSidebar(root, folder string) {
	prefs := w.sh.prefs
	if !prefs.navigatorShown() {
		prefs.setNavigatorShown(true)
	}
	keys := folderChain(root, folder)
	prefs.setRowsExpanded(true, keys...)
	w.nav.query = "" // the search may be hiding the row
	w.nav.reveal = keys[len(keys)-1]
	changed()
}

// showNavigatorButton brings the collapsed sidebar back, from the title bar.
func showNavigatorButton(prefs *prefs) {
	navButton(lucide.PanelLeft(), "Show sidebar", 28).OnClick(func() { prefs.setNavigatorShown(true) })
}

// navButton is a quiet icon button of the sidebar, size square.
func navButton(icon *ui.SVG, label string, size float32) ui.Element {
	return components.IconButton(icon, label, components.IconButtonPlain).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Padding(0), style.Radius(6), style.TextColor(palette.tertiary))
}

func navIcon(icon *ui.SVG, size float32) ui.Element {
	return components.Icon(icon).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(palette.tertiary))
}

// navCaption is the small grey text of the sidebar.
func navCaption(text string) {
	components.Text(text).Style(style.FontSize(12), style.TextColor(palette.tertiary), style.SingleLine(true), style.NoShrink(true))
}

// navRowButton is the face of a row, raised while selected and under the
// pointer.
func navRowButton(label string) ui.Element {
	p := palette
	return components.Button("", components.ButtonGhost).Label(label).
		Style(style.Width(style.Fill), style.Height(navRowHeight), style.Padding(0, 8), style.Radius(6), style.Justify(style.Start), style.TextAlign(style.Start),
			style.GroupHover(style.Background(p.raised)), style.Checked(style.Background(p.raised), style.TextColor(p.text)))
}

// navContent lays out what a row's button holds.
func navContent(content func()) {
	ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(content)
}

// navLink is one of the sidebar's fixed rows: Home and Settings.
func navLink(icon *ui.SVG, label string, selected func() bool, open func()) {
	p := palette
	chosen := live(selected)
	ui.Row().Style(style.Width(style.Fill)).Group().Children(func() {
		navRowButton(label).Selected(chosen).OnClick(open).Children(func() {
			navContent(func() {
				navIcon(icon, 16).Style(style.When(chosen, style.TextColor(p.text)))
				components.Text(label).Style(style.FontSize(13), style.TextColor(p.muted), style.When(chosen, style.TextColor(p.text), style.FontWeight(500)), style.SingleLine(true))
			})
		})
	})
}

// navigator is the sidebar.
func (w *editorWindow) navigator() {
	p := palette
	rows := ui.NewMemoFunc(live(func() []navRow { return navigatorRows(w.spaces, w.sh.prefs.rowExpanded, w.nav.search()) }), slices.Equal[[]navRow])
	cursor := ui.NewMemo(live(func() string {
		if w.nav.search() == "" {
			return ""
		}
		return searchCursor(rows.Get(), w.nav.cursor, w.editor())
	}))
	column := ui.Column().Label("Sidebar").Style(style.Width(live(func() float32 { return navigatorSize.width(w.sh.prefs.NavigatorWidth) })), style.Height(style.Fill), style.MinWidth(navigatorSize.min), style.Background(p.bg), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border))
	column.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyEscape || k.Mods != 0 || w.nav.query == "" {
			return false
		}
		w.clearSearch()
		return true
	})
	column.Children(func() {
		resizeHandle(w.sh.prefs, "navigator-resize", "Resize sidebar", navigatorSize, &w.sh.prefs.NavigatorWidth, true, nil)
		ui.Row().Style(style.Width(style.Fill), style.Height(titleBarHeight), style.NoShrink(true), style.Padding(0, 8, 0, 12), style.Align(style.Center)).DragWindow().Children(func() {
			ui.Spacer().Style(style.Grow(1), style.Height(style.Fill)).DragWindow()
			navButton(lucide.PanelLeft(), "Hide sidebar", 28).OnClick(func() { w.sh.prefs.setNavigatorShown(false) })
		})
		w.navigatorSearch(rows, cursor)
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 8, 0)).Children(func() {
			navLink(lucide.House(), "Home", func() bool { return w.editor() == nil && !w.settings }, w.showHome)
			ui.Row().Style(style.Width(style.Fill), style.Height(navRowHeight), style.Margin(16, 0, 2), style.Padding(0, 8), style.Align(style.Center)).Children(func() {
				navCaption("Projects")
				ui.Spacer().Style(style.Grow(1))
				if !inBrowser {
					navButton(lucide.Plus(), "Open project", 20).OnClick(w.addProject)
				}
			})
		})
		w.navigatorTree(rows, cursor)
		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border)).Children(func() {
			navLink(lucide.Settings(), "Settings", func() bool { return w.editor() == nil && w.settings }, w.showSettings)
		})
	})
}

// clearSearch empties the search field, which shows the tree as it was.
func (w *editorWindow) clearSearch() {
	w.nav.query, w.nav.cursor = "", ""
	changed()
}

// navigatorSearch is the field that filters the tree. The arrows move among
// the results, Enter shows the one they are on and Escape clears it.
func (w *editorWindow) navigatorSearch(rows *ui.Memo[[]navRow], cursor *ui.Memo[string]) {
	p := palette
	searching := live(func() bool { return w.nav.search() != "" })
	ui.Column().Style(style.Width(style.Fill), style.Padding(4, 8)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(30), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Radius(6), style.Background(p.raised),
			style.BorderWidth(1), style.BorderColor(p.raised), style.FocusWithin(style.BorderColor(p.accent))).Children(func() {
			navIcon(lucide.Search(), 14)
			text := bound(func() string { return w.nav.query }, func(v string) { w.nav.query, w.nav.cursor = v, "" })
			field := ui.TextInputBase(text).Placeholder("Search")
			field.Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).Label("Search designs")
			field.OnTextKey(func(k ui.TextKey) bool {
				var by int
				switch {
				case k.Mods != 0 || !searching():
					return false
				case k.Key == ui.KeyDown:
					by = 1
				case k.Key == ui.KeyUp:
					by = -1
				default:
					return false
				}
				w.nav.cursor = stepCursor(rows.Peek(), cursor.Peek(), by)
				w.nav.reveal = w.nav.cursor
				changed()
				return true
			})
			field.OnSubmit(func() {
				key := cursor.Peek()
				if i := slices.IndexFunc(rows.Peek(), func(r navRow) bool { return r.key == key }); i >= 0 {
					r := rows.Peek()[i]
					w.showDesign(r.space, r.app, r.path)
					changed()
				}
			})
			ui.Show(searching, func() {
				ui.Text(live(func() string { return matchCount(rows.Get()) })).Style(style.FontSize(12), style.TextColor(p.tertiary), style.NoShrink(true))
			}, func() { navCaption(searchKey.String()) })
		})
	})
}

// matchCount says how many designs and design systems rows list.
func matchCount(rows []navRow) string {
	n := 0
	for _, r := range rows {
		if r.isDesign() {
			n++
		}
	}
	return textfmt.Count(n, "design", "designs")
}

// navigatorTree is the projects and their designs. Only the rows in view are
// built.
func (w *editorWindow) navigatorTree(rows *ui.Memo[[]navRow], cursor *ui.Memo[string]) {
	list := ui.List(rows, func(r navRow) string { return r.key }, func(r navRow, _ ui.ListRow) { w.navigatorRow(r, cursor) }).
		Label("Projects").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(0, 8, 8), style.Gap(2))
	ui.Watch(live(func() string { return w.nav.reveal }), func(key, _ string) {
		if key == "" {
			return
		}
		w.nav.reveal = ""
		changed()
		ui.Flush()
		if i := slices.IndexFunc(rows.Peek(), func(r navRow) bool { return r.key == key }); i >= 0 {
			list.Reveal(i, 0, navRowHeight)
		}
	})
	// A design that comes into view shows in the tree.
	ui.Watch(live(w.editor), func(app, _ *editorApp) {
		if app == nil || app.space == nil {
			return
		}
		// The project's row is open by default, its folders' are folded.
		folded := slices.DeleteFunc(app.space.revealKeys(app), func(key string) bool { return w.sh.prefs.rowExpanded(key, key == app.space.key) })
		if len(folded) > 0 {
			w.sh.prefs.setRowsExpanded(true, folded...)
			changed()
			ui.Flush()
		}
		if i := slices.IndexFunc(rows.Peek(), func(r navRow) bool { return r.app == app }); i >= 0 {
			list.Reveal(i, 0, navRowHeight)
		}
	})
}

func (w *editorWindow) navigatorRow(r navRow, cursor *ui.Memo[string]) {
	switch r.kind {
	case navProject:
		w.navigatorProjectRow(r)
	case navFolder:
		w.navigatorFolderRow(r)
	case navGap:
		ui.Box().Style(style.Width(style.Fill), style.Height(8))
	case navNote:
		components.Text(r.name).Tooltip(r.name).Style(style.Width(style.Fill), style.Padding(4, 8, 4, 28), style.FontSize(12), style.TextColor(palette.tertiary), style.SingleLine(true))
	case navDesign, navSystem, navArt:
		w.navigatorDesignRow(r, cursor)
	}
}

func navChevron(open bool) {
	if open {
		navIcon(lucide.ChevronDown(), 14)
		return
	}
	navIcon(lucide.ChevronRight(), 14)
}

// navIndent is the room before a row at depth.
func navIndent(depth int) {
	if depth > 0 {
		// The gap after it is part of the indent.
		ui.Box().Style(style.Width(float32(20*depth)-6), style.NoShrink(true))
	}
}

// toggleRow folds or opens a project or folder. A search shows its results
// unfolded, and leaves what was folded as it was.
func (w *editorWindow) toggleRow(r navRow) {
	if w.nav.search() == "" {
		w.sh.prefs.setRowsExpanded(!r.open, r.key)
	}
}

// noteRow remembers the row last used, whose folder takes what ⌘N and ⇧⌘N
// make while the same view shows.
func (w *editorWindow) noteRow(key string) {
	w.nav.focused, w.nav.focusedOn = key, w.page()
}

// trackFocus notes the row the keyboard focus reaches. A click notes its row
// itself: folding makes the row anew, which drops the focus without saying so.
func (w *editorWindow) trackFocus(button ui.Element, key string) {
	button.OnFocus(func(on bool) {
		switch {
		case on:
			w.noteRow(key)
		case w.nav.focused == key:
			w.nav.focused = ""
		}
	})
}

func (w *editorWindow) navigatorFolderRow(r navRow) {
	p := palette
	icon := lucide.Folder()
	if r.open {
		icon = lucide.FolderOpen()
	}
	row := ui.Row().Style(style.Width(style.Fill)).Group()
	// Drawn in the window, which shows the item that deletes as one.
	row.PopoverMenu(func(m *ui.Menu) { w.folderMenu(m, r) })
	row.Children(func() {
		button := navRowButton("Folder " + r.name).Expanded(r.open).OnClick(func() {
			w.noteRow(r.key)
			w.toggleRow(r)
		})
		w.trackFocus(button, r.key)
		button.Children(func() {
			navContent(func() {
				navIndent(r.depth)
				navChevron(r.open)
				navIcon(icon, 16)
				components.Text(r.name).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				navDot("Changed by agent", p.accent, func() bool { return r.unseen })
				navCaption(strconv.Itoa(r.count))
			})
		})
		w.folderNamePopover(button, r)
	})
}

// navigatorDesignRow is a design, design system or art file. Clicking it shows it,
// opening it when it is not; double-clicking it renames its file.
func (w *editorWindow) navigatorDesignRow(r navRow, cursor *ui.Memo[string]) {
	p := palette
	// While searching, the row raised is the one Enter shows.
	selected := live(func() bool {
		if w.nav.search() != "" {
			return cursor.Get() == r.key
		}
		return r.app != nil && w.editor() == r.app
	})
	ink := func() style.Color {
		if selected() {
			return p.text
		}
		return p.muted
	}
	icon := lucide.LayoutTemplate()
	switch r.kind { //nolint:exhaustive // only files that are not designs differ
	case navSystem:
		icon = lucide.SwatchBook()
	case navArt:
		icon = lucide.PenTool()
	}
	row := ui.Row().Style(style.Width(style.Fill)).Group()
	row.ContextMenu(func(m *ui.Menu) { w.designMenu(m, r) })
	row.Children(func() {
		button := navRowButton(r.name).Selected(selected).Tooltip(r.path)
		button.OnClick(func() {
			w.nav.cursor = r.key
			w.noteRow(r.key)
			w.showDesign(r.space, r.app, r.path)
		})
		w.trackFocus(button, r.key)
		button.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
				w.startRename(r)
			}
		})
		button.Children(func() {
			navContent(func() {
				navIndent(r.depth)
				if r.depth <= 1 {
					ui.Box().Style(style.Width(14), style.NoShrink(true))
				}
				navIcon(icon, 16).Style(style.When(selected, style.TextColor(p.text)))
				components.Text(r.name).Style(style.FontSize(13), style.TextColor(ink), style.When(selected, style.FontWeight(500)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				switch r.kind { //nolint:exhaustive // only files that are not designs differ
				case navSystem:
					navCaption("system")
				case navArt:
					navCaption("art")
				}
				// A design outside every project has no project row to show
				// its agent.
				if r.space.key == "" {
					agentStatus(r.space)
				}
				navDot("Changed by agent", p.accent, func() bool { return r.space.unseenChange(r.path) })
				navDot("Unsaved changes", p.warning, func() bool { return r.app != nil && r.app.doc.State().Edited })
			})
		})
		w.renamePopover(button, r)
	})
}

// navDot is a small mark on a row, shown while shown holds.
func navDot(label string, color style.Color, shown func() bool) {
	ui.Box().Label(label).Style(style.Width(6), style.Height(6), style.NoShrink(true), style.Radius(3), style.Background(color)).
		Hidden(live(func() bool { return !shown() }))
}

// agentStatus marks a reply not yet seen and a running turn.
func agentStatus(s *workspace) {
	navDot("Agent replied", palette.danger, func() bool { return s.unseenReply })
	ui.Show(live(s.running), func() {
		components.Spinner(components.SpinnerRing).Label("Agent running").Style(style.Width(14), style.Height(14))
	})
}

// navigatorProjectRow is a project: folded or not, its agent and branch show.
// Under the pointer its menu takes the branch's place.
func (w *editorWindow) navigatorProjectRow(r navRow) {
	p := palette
	s := r.space
	row := ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Group()
	row.ContextMenu(func(m *ui.Menu) { w.projectMenu(m, s) })
	row.Children(func() {
		button := navRowButton("Project " + r.name).Tooltip(displayProjectPath(s.key)).Expanded(r.open).OnClick(func() {
			w.noteRow(r.key)
			w.toggleRow(r)
		})
		w.trackFocus(button, r.key)
		button.Children(func() {
			navContent(func() {
				navChevron(r.open)
				projectAvatar(r.name, 20, 4, 11)
				components.Text(r.name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
				ui.Spacer().Style(style.Grow(1))
				if !r.open {
					navDot("Unsaved changes", p.warning, s.edited)
				}
				agentStatus(s)
				ui.Show(live(func() bool { return s.scan.missing }), func() {
					navIcon(lucide.TriangleAlert(), 14).Label("Folder not found").Tooltip("Folder not found").Style(style.TextColor(p.warning))
				})
				branchChip(s)
			})
		})
		w.folderNamePopover(button, r)
		navButton(lucide.Ellipsis(), "Project actions", 20).
			Style(style.Position(style.Absolute), style.Top((navRowHeight-20)/2), style.Right(8), style.Opacity(0), style.GroupHover(style.Opacity(1)), style.FocusVisible(style.Opacity(1))).
			PopoverMenuButton(func(m *ui.Menu) { w.projectMenu(m, s) })
	})
}

// branchChip names the branch checked out in the project's repository, and
// keeps the menu's room while the project has none.
func branchChip(s *workspace) {
	ui.Show(live(func() bool { return s.scan.branch != "" }), func() {
		branchLabel(live(func() string { return s.scan.branch })).
			Style(style.MaxWidth(128), style.MinWidth(32), style.Shrink(4), style.Overflow(style.Clip), style.GroupHover(style.Opacity(0)))
	}, func() {
		ui.Box().Style(style.Width(20), style.NoShrink(true))
	})
}

// branchLabel is a branch in its outlined chip.
func branchLabel(branch func() string) ui.Element {
	p := palette
	chip := ui.Row().Style(style.Padding(2, 6), style.Gap(4), style.Align(style.Center), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.strong))
	chip.Children(func() {
		navIcon(lucide.GitBranch(), 12)
		ui.Text(branch).Style(style.Font(monoFont), style.FontSize(11), style.TextColor(p.tertiary), style.SingleLine(true), style.MinWidth(0))
	})
	return chip
}
