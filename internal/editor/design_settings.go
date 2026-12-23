package editor

// design_settings.go: what the Properties tab shows with nothing selected: the
// design itself, its design system, component libraries, metadata and export.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// designSettings is the Properties tab of the design as a whole.
func (a *editorApp) designSettings() {
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		a.designHeader()
		ui.Show(live(func() bool { return a.cv.Doc.DesignSystem() == nil }), a.designSystemSection, func() {
			// A system's own modes; a design's are with its system.
			ui.Column().Style(style.Width(style.Fill), style.Padding(12, 0)).Children(a.designModes)
		})
		a.designLibrariesSection()
		a.designNotices()
		a.metadataSection()
		a.exportSection()
	})
}

// designHeader names the design, says what it is and counts its screens.
func (a *editorApp) designHeader() {
	p := appPalette()
	type header struct {
		name, kind string
		screens    int
	}
	ui.DynamicOn(live(func() header {
		kind := "Design"
		switch doc := a.cv.Doc; {
		case doc.ComponentLibrary() != nil:
			kind = "Component library"
		case doc.DesignSystem() != nil:
			kind = "Design system"
		}
		return header{a.designName(), kind, a.cv.Doc.ScreenCount()}
	}), func(h header) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(2), style.Padding(0, 0, 12), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.File()).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
				components.Text(h.name).Style(style.FontSize(14), style.FontWeight(500), style.MinWidth(0), style.SingleLine(true))
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 0, 24)).Children(func() {
				components.Text(h.kind).Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1), style.SingleLine(true))
				components.Text(countNoun(h.screens, "screen")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
	})
}

// designSystemSection is the design's system: which one, what it holds, the
// mode the design shows and how much of the design is bound to it.
func (a *editorApp) designSystemSection() {
	type state struct {
		linked, title, failures string
		saved                   bool
		pending                 systemChoice
	}
	ui.DynamicOn(live(func() state {
		linked, title := a.linkedSystem()
		return state{linked, title, strings.Join(a.systemFailures(), "\n"), a.doc != nil && a.doc.Path() != "", a.pendingChoice()}
	}), func(st state) {
		p := appPalette()
		o := sectionOptions{quiet: true}
		if st.linked != "" {
			o.action = func() {
				components.IconButton(lucide.Ellipsis(), "Design system options", components.IconButtonCompact).Style(style.TextColor(p.muted)).
					PopoverMenuButton(func(m *ui.Menu) {
						m.Item("Open system file").OnClick(act(func() { a.openNavigationDocument(st.linked) }))
						m.Item("Detach system").OnClick(act(a.detachDesignSystem))
					})
			}
		}
		sectionWith("Design system", o, func() {
			a.designSystemField(st.linked, st.title, st.saved, st.pending)
			if !st.saved {
				components.Text("Save the design before linking a system.").Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
			}
			for _, failure := range a.systemFailures() {
				components.Text(failure).Style(style.FontSize(12), style.TextColor(p.danger), style.Width(style.Fill))
			}
			switch {
			case st.pending != systemChoice{}:
				a.systemConfirmation(st.pending)
			case st.linked == "":
				components.Text("Colours, spacing and type here are plain values. Attaching a system binds the ones that match its tokens, and the rest stay as they are.").
					Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
				a.designModes()
			default:
				a.systemContents()
				a.designModes()
				a.boundValues()
			}
		})
	})
}

// designSystemField names the system, or offers to attach one, and opens the
// picker of systems.
func (a *editorApp) designSystemField(linked, title string, saved bool, pending systemChoice) {
	p := appPalette()
	open := bound(func() bool { return a.systemPicker.open }, func(v bool) {
		a.systemPicker.open, a.systemPicker.query = v, ""
	})
	name, file, label := title, filepath.Base(linked), "Change design system"
	if pending != (systemChoice{}) {
		name, file = pending.look, "Starter look"
		if pending.look == "" {
			file = filepath.Base(pending.path)
			name = a.systemTitle(pending.path)
		}
	}
	empty := linked == "" && pending == (systemChoice{})
	height := float32(48)
	if empty {
		height, label = 40, "Attach design system"
	}
	field := components.Button("", components.ButtonGhost).Label(label).Disabled(!saved).
		Style(style.Width(style.Fill), style.Height(height), style.Padding(0, 8), style.Radius(6), style.BorderWidth(1), style.BorderColor(p.strong),
			style.When(open.Get, style.BorderColor(p.accent)))
	field.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
			if empty {
				components.Icon(lucide.Plus()).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
				components.Text("Attach a design system").Style(style.FontSize(13), style.TextColor(p.muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			} else {
				ui.Row().Style(style.Width(28), style.Height(28), style.NoShrink(true), style.Radius(6), style.Background(p.raised), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					components.Icon(lucide.Palette()).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					components.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
					components.Text(file).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
				})
			}
			components.Icon(lucide.ChevronsUpDown()).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.tertiary))
		})
	})
	field.OnClick(func() { open.Set(!open.Peek()) })
	a.systemPickerPopover(field, open, linked)
}

// systemTitle is what the project's list calls the system at path, else its
// file name.
func (a *editorApp) systemTitle(path string) string {
	for _, d := range a.nav.designs {
		if d.System && docpath.Canonical(d.Path) == docpath.Canonical(path) {
			return d.Name
		}
	}
	return docpath.Title(filepath.Base(path))
}

// designStateKey changes when what is read from the design may have.
type designStateKey struct {
	doc      *ble.Document
	revision uint64
	theme    string
}

func (a *editorApp) designStateKey() designStateKey {
	return designStateKey{a.cv.Doc, a.cv.Doc.Revision(), fmt.Sprint(a.cv.Doc.ThemeOverride)}
}

// systemContents counts what the attached system holds.
func (a *editorApp) systemContents() {
	ui.DynamicOn(live(a.designStateKey), func(designStateKey) {
		context := a.cv.Doc.DesignSystemContext()
		if context == nil || context.Unavailable != "" {
			return
		}
		tokens := 0
		for _, token := range context.Tokens {
			if token.RenamedTo == "" {
				tokens++
			}
		}
		components.Text(strings.Join([]string{
			countNoun(tokens, "token"), countNoun(len(context.TextStyles), "text style"), countNoun(len(context.Components), "component"),
		}, " · ")).Style(style.FontSize(12), style.TextColor(appPalette().muted), style.Width(style.Fill))
	})
}

// boundValues says how much of the design is bound to its system, and leads
// to the values that could be.
func (a *editorApp) boundValues() {
	p := appPalette()
	type counts struct{ bound, unbound int }
	ui.DynamicOn(live(func() counts { c := a.checkedDesign(); return counts{c.bound, c.unbound} }), func(c counts) {
		bound, unbound := c.bound, c.unbound
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			components.Icon(lucide.Link()).Style(style.Width(12), style.Height(12), style.TextColor(p.muted))
			components.Text(countNoun(bound, "value")+" bound").Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1), style.SingleLine(true))
			if unbound == 0 {
				return
			}
			label := groupedCount(unbound) + " to bind"
			link := components.Button("", components.ButtonGhost).Label(label).Style(style.Height(20), style.Padding(0, 4), style.Radius(4))
			link.Children(func() {
				components.Text(label).Style(style.FontSize(12), style.TextColor(p.accent), style.SingleLine(true))
			})
			link.OnClick(func() { a.inspectorTab = "Design" })
		})
	})
}

// designModes chooses the modes the whole design shows.
func (a *editorApp) designModes() {
	ui.DynamicOn(live(func() string { return fmt.Sprint(designTheme(a.cv.Doc)) }), func(string) {
		s := a.cv
		themes, shown := designTheme(s.Doc)
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			for _, axis := range slices.Sorted(maps.Keys(themes)) {
				choose := func(mode string) {
					if s.Doc.ThemeOverride == nil {
						s.Doc.ThemeOverride = ble.Theme{}
					}
					s.Doc.ThemeOverride[axis] = mode
					s.InvalidateLayout()
				}
				// More modes than this do not fit side by side.
				if len(themes[axis]) > 3 {
					themeRow(axis, shown[axis], "", false, func(m *ui.Menu) {
						for _, mode := range themes[axis] {
							m.Item(mode).Checked(mode == shown[axis]).OnClick(act(func() { choose(mode) }))
						}
					})
					continue
				}
				segments := make([]segment, len(themes[axis]))
				for i, mode := range themes[axis] {
					segments[i] = segment{value: mode, label: "Theme " + axis + ": " + mode, text: mode}
				}
				ui.Row().Key("theme-"+axis).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Text(optionName(axis)).Style(style.FontSize(12), style.TextColor(appPalette().muted), style.Width(56), style.SingleLine(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						segmented("mode-"+axis, shown[axis], segments, choose)
					})
				})
			}
		})
	})
}

// usedLibrary is a library the design imports besides its system.
type usedLibrary struct{ alias, name string }

func (a *editorApp) usedLibraries() []usedLibrary {
	doc := a.cv.Doc
	var used []usedLibrary
	for _, alias := range slices.Sorted(maps.Keys(doc.Imports)) {
		if doc.Blueline != nil && doc.Blueline.DesignSystemAlias == alias {
			continue
		}
		name := docpath.Title(filepath.Base(doc.Imports[alias]))
		switch lib := doc.Library(alias); {
		case lib == nil:
		case lib.DesignSystem() != nil:
			name = lib.DesignSystem().Title
		default:
			name = libraryHeading(alias, lib)
		}
		used = append(used, usedLibrary{alias, name})
	}
	return used
}

// designLibrariesSection lists the libraries the design takes components from
// and adds the project's.
func (a *editorApp) designLibrariesSection() {
	p := appPalette()
	o := sectionOptions{
		quiet: true,
		empty: func() bool { return len(a.usedLibraries()) == 0 && a.libraryError == "" },
		action: func() {
			components.IconButton(lucide.Plus(), "Add component library", components.IconButtonCompact).Style(style.TextColor(p.tertiary)).
				PopoverMenuButton(a.addLibraryMenu)
		},
	}
	sectionWith("Component libraries", o, func() {
		ui.DynamicOn(live(func() string { return fmt.Sprint(a.usedLibraries()) }), func(string) {
			for _, lib := range a.usedLibraries() {
				ui.Row().Key("design-library-"+lib.alias).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(lucide.Library()).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
					components.Text(lib.name).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					a.stopUsingLibraryButton(lib.name, lib.alias)
				})
			}
		})
		ui.Show(live(func() bool { return a.libraryError != "" }), func() {
			ui.Text(live(func() string { return a.libraryError })).Style(style.FontSize(12), style.TextColor(p.danger), style.Width(style.Fill))
		})
	})
}

// addLibraryMenu offers the project's library copies the design does not use.
func (a *editorApp) addLibraryMenu(m *ui.Menu) {
	listed := false
	if project := a.activeProject(); project != nil {
		a.projectLibs.refresh(*project, false)
		for _, lib := range a.projectLibs.items {
			if lib.Err != nil || a.cv.Doc.ImportsPath(lib.Path) {
				continue
			}
			listed = true
			m.Item(lib.Name).OnClick(act(func() {
				a.libraryError = ""
				if _, err := a.cv.WS.UseLibrary(lib.Path); err != nil {
					a.libraryError = lib.Name + ": " + err.Error()
				}
				collapsedSections["Component libraries"] = false
			}))
		}
	}
	if !listed {
		m.Item("No other libraries in this project").Disabled(true)
	}
}

// designNotices are the problems with what the design depends on.
func (a *editorApp) designNotices() {
	rebuilt(func() {
		libErrs := a.cv.Doc.LibErrors()
		for _, alias := range slices.Sorted(maps.Keys(libErrs)) {
			components.Text("Library " + alias + ": " + libErrs[alias].Error()).Style(style.Margin(12, 0, 0))
		}
	})
	a.missingFontsSection()
	rebuilt(func() {
		if missing := a.cv.missingDependencies(); len(missing) > 0 {
			components.Text("Missing dependencies").Style(style.FontWeight(500), style.Margin(12, 0, 0))
			for _, m := range missing {
				components.Text(m)
			}
		}
	})
}

// countNoun is "1 screen" or "38 screens".
func countNoun(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return groupedCount(n) + " " + noun
}

// groupedCount writes a count with its thousands set apart: 11,428.
func groupedCount(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
