package editor

// library_binding_view.go: the token-contract binding editor on the project's
// Libraries section. Each vendored library lists its contract tokens and what
// they are bound to in the project's design system; edits go through the
// library document's workspace so they are undoable and live.

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const libraryDefaultChoice = "Library default"

// bindingEditor is the editor state for every vendored library of a project.
type bindingEditor struct {
	open      map[string]bool                  // slug: editor expanded
	system    map[string]string                // slug: chosen design system path
	literals  map[string]*string               // slug/token: literal draft
	docs      map[string]*ble.Document         // slug: parsed copy, dropped after edits
	proposals map[string][]ble.BindingProposal // slug: auto-match suggestions
	systems   []projects.Design                // design systems of the project
	scanned   time.Time
	err       string
}

func (b *bindingEditor) reset() {
	b.docs, b.proposals = nil, nil
}

// refreshSystems rescans the project's design systems and drops the cached
// library documents, at most once per rescan interval.
func (b *bindingEditor) refreshSystems(p projects.Project) {
	if time.Since(b.scanned) < libraryRescan {
		return
	}
	b.scanned = time.Now()
	b.docs = nil
	found, err := projects.DiscoverDesigns(p)
	if err != nil {
		b.err = err.Error()
		return
	}
	b.systems = slices.DeleteFunc(found, func(d projects.Design) bool { return !d.System || d.Library || d.Err != nil })
}

func (b *bindingEditor) doc(lib libraries.Vendored) *ble.Document {
	if d := b.docs[lib.Slug]; d != nil {
		return d
	}
	d, err := designfile.Load(lib.Path)
	if err != nil {
		b.err = err.Error()
		return nil
	}
	if b.docs == nil {
		b.docs = map[string]*ble.Document{}
	}
	b.docs[lib.Slug] = d
	return d
}

// systemPath is the design system chosen for lib: the one its bindings use,
// else the project's only one.
func (b *bindingEditor) systemPath(lib libraries.Vendored, doc *ble.Document) string {
	if path := b.system[lib.Slug]; path != "" {
		return path
	}
	if meta := doc.ComponentLibrary(); meta.BindingImport != nil && doc.Imports[meta.BindingImport.Alias] != "" {
		return docpath.Canonical(doc.ImportPath(meta.BindingImport.Alias))
	}
	if len(b.systems) == 1 {
		return docpath.Canonical(b.systems[0].Path)
	}
	return ""
}

func (b *bindingEditor) systemTitle(path string) string {
	for _, s := range b.systems {
		if docpath.Canonical(s.Path) == path {
			return s.Name
		}
	}
	return ""
}

// editLibrary applies fn to the library's document and refreshes what depends
// on it.
func (l *projectLibraries) editLibrary(tools *toolhost.Host, lib libraries.Vendored, fn func(*ble.Workspace) error) {
	l.bind.err = ""
	if err := tools.EditLibrary(lib.Path, fn); err != nil {
		l.bind.err = err.Error()
	}
	l.bind.reset()
}

func (l *projectLibraries) bindTokens(tools *toolhost.Host, lib libraries.Vendored, systemPath string, targets map[string]ble.BindingTarget) {
	l.editLibrary(tools, lib, func(ws *ble.Workspace) error { return ws.BindContract(systemPath, targets) })
}

func (l *projectLibraries) unbindToken(tools *toolhost.Host, lib libraries.Vendored, token string) {
	l.editLibrary(tools, lib, func(ws *ble.Workspace) error { return ws.UnbindContract(token) })
}

func (l *projectLibraries) autoMatch(lib libraries.Vendored, doc *ble.Document, systemPath string) {
	l.bind.err = ""
	system, err := ble.OpenBindingSystem(systemPath)
	if err != nil {
		l.bind.err = err.Error()
		return
	}
	if l.bind.proposals == nil {
		l.bind.proposals = map[string][]ble.BindingProposal{}
	}
	l.bind.proposals[lib.Slug] = doc.ProposeBindings(system)
	if len(l.bind.proposals[lib.Slug]) == 0 {
		l.bind.err = "No matching tokens found for the unbound contract tokens."
	}
}

func (l *projectLibraries) acceptProposals(tools *toolhost.Host, lib libraries.Vendored, systemPath string, accepted []ble.BindingProposal) {
	targets := map[string]ble.BindingTarget{}
	for _, p := range accepted {
		targets[p.Contract] = ble.BindingTarget{Token: p.Token}
	}
	l.bindTokens(tools, lib, systemPath, targets)
}

// bindingRow is one contract token of a library as the binding editor shows it.
type bindingRow struct {
	token            ble.ContractToken
	binding          ble.TokenBinding
	bound, isLiteral bool
	choice           string
	options          []string
	summary, issue   string
	swatch           string // hex of a colour token that resolves, else empty
	noTokens         bool   // the design system has no token of the right type
}

// bindingView is what a library's binding editor shows.
type bindingView struct {
	systems   []string
	path      string
	title     string
	empty     bool
	err       string
	proposals []ble.BindingProposal
	rows      []bindingRow
}

// bindingSnapshot reads what the binding editor of lib shows, or false while
// the library cannot be read.
func (d *dashboard) bindingSnapshot(p projects.Project, lib libraries.Vendored) (bindingView, bool) {
	b := &d.projectLibs.bind
	b.refreshSystems(p)
	doc := b.doc(lib)
	if doc == nil {
		return bindingView{}, false
	}
	meta := doc.ComponentLibrary()
	path := b.systemPath(lib, doc)
	view := bindingView{path: path, title: b.systemTitle(path), empty: len(meta.Contract) == 0, err: b.err, proposals: b.proposals[lib.Slug]}
	var system *ble.Document
	if path != "" {
		var err error
		if system, err = ble.OpenBindingSystem(path); err != nil && view.err == "" {
			view.err = err.Error()
		}
	}
	for _, s := range b.systems {
		view.systems = append(view.systems, s.Name)
	}
	alias := ""
	if meta.BindingImport != nil {
		alias = meta.BindingImport.Alias
	}
	for _, token := range meta.Contract {
		binding, bound := meta.Bindings[token.Name]
		current, isToken := binding.BoundToken(alias)
		row := bindingRow{token: token, binding: binding, bound: bound, isLiteral: bound && !isToken, choice: libraryDefaultChoice, issue: doc.BindingIssue(token.Name)}
		if isToken {
			row.choice = current
		}
		if system != nil {
			for _, name := range slices.Sorted(maps.Keys(system.Variables)) {
				if system.Variables[name].Type == token.Type && system.DesignSystem().Tokens[name].RenamedTo == "" {
					row.options = append(row.options, name)
				}
			}
		}
		if isToken && !slices.Contains(row.options, current) {
			row.options = append(row.options, current) // keep a missing token visible
		}
		row.options = append([]string{libraryDefaultChoice}, row.options...)
		row.noTokens = system != nil && len(row.options) == 1 && !bound
		row.summary = bindingSummary(token, bound, isToken, current, doc)
		if value, err := doc.Eval("$"+token.Name, nil); err == nil {
			if hex, _ := value.(string); token.Type == "color" && strings.HasPrefix(hex, "#") {
				if _, err := style.ParseHex(hex); err == nil {
					row.swatch = hex
				}
			}
		}
		view.rows = append(view.rows, row)
	}
	return view, true
}

// bindingEditorView is the expandable binding editor of one vendored library.
// It is made again when what it shows changes, not as a literal is typed.
func (d *dashboard) bindingEditorView(p projects.Project, lib libraries.Vendored) {
	// The body shows the snapshot its key was made from.
	var view bindingView
	var readable bool
	ui.DynamicOn(live(func() string {
		view, readable = d.bindingSnapshot(p, lib)
		return fmt.Sprintf("%+v", view)
	}), func(string) {
		if readable {
			d.bindingEditorBody(lib, view)
		}
	})
}

func (d *dashboard) bindingEditorBody(lib libraries.Vendored, view bindingView) {
	colors := palette
	b := &d.projectLibs.bind
	ui.Column().Key("bindings-"+lib.Slug).Style(style.Width(style.Fill), style.Gap(10), style.Padding(12), style.Radius(8), style.Background(colors.panel), style.BorderWidth(1), style.BorderColor(colors.border)).Children(func() {
		if len(view.systems) == 0 {
			components.Text("This project has no design system. Create one, then bind this library's tokens to it.").Style(style.FontSize(12), style.TextColor(colors.muted))
		} else {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Text("Design system").Style(style.FontSize(12), style.TextColor(colors.muted))
				byName := map[string]string{}
				for _, s := range b.systems {
					byName[s.Name] = docpath.Canonical(s.Path)
				}
				choiceSelect("Design system for "+lib.Name, func() string { return view.title }, view.systems, func(name string) {
					if b.system == nil {
						b.system = map[string]string{}
					}
					b.system[lib.Slug] = byName[name]
				}, 140)
				components.Button("Auto-match", components.ButtonSecondary).Label("Auto-match " + lib.Name).Disabled(view.path == "").
					Tooltip("Propose bindings for the unbound tokens by name").OnClick(func() { d.projectLibs.autoMatch(lib, b.doc(lib), view.path) })
			})
		}
		d.proposalsView(lib, view.path, view.proposals)
		if view.empty {
			components.Text("This library's contract is empty; it needs nothing from a design system.").Style(style.FontSize(12), style.TextColor(colors.muted))
		}
		for _, row := range view.rows {
			d.bindingRow(lib, view.path, row)
		}
		if view.err != "" {
			components.Text(view.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
	})
}

func (d *dashboard) proposalsView(lib libraries.Vendored, path string, proposals []ble.BindingProposal) {
	b := &d.projectLibs.bind
	if len(proposals) == 0 {
		return
	}
	colors := palette
	ui.Column().Key("proposals-"+lib.Slug).Style(style.Width(style.Fill), style.Gap(6), style.Padding(10), style.Radius(6), style.Background(colors.raised)).Children(func() {
		components.Text("Proposed matches. Nothing is bound until you accept.").Style(style.FontSize(12), style.FontWeight(style.Bold))
		for _, pr := range proposals {
			why := "same name"
			if pr.Reason == "alias" {
				why = "similar name"
			}
			ui.Row().Key("proposal-"+pr.Contract).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Text(fmt.Sprintf("$%s  →  %s", pr.Contract, pr.Token)).Style(style.Grow(1), style.SingleLine(true))
				components.Text(why).Style(style.FontSize(11), style.TextColor(colors.muted))
				components.Button("Accept", components.ButtonSecondary).Label("Accept " + pr.Contract + " to " + pr.Token).OnClick(func() {
					d.projectLibs.acceptProposals(d.sh.tools, lib, path, []ble.BindingProposal{pr})
				})
			})
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			components.Button("Accept all", components.ButtonPrimary).OnClick(func() { d.projectLibs.acceptProposals(d.sh.tools, lib, path, proposals) })
			components.Button("Dismiss", components.ButtonGhost).OnClick(func() { delete(b.proposals, lib.Slug) })
		})
	})
}

func (d *dashboard) bindingRow(lib libraries.Vendored, path string, row bindingRow) {
	colors := palette
	token := row.token
	key := lib.Slug + "/" + token.Name
	ui.Column().Key("binding-"+key).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
			bindingPreview(row.swatch)
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				components.Text("$"+token.Name).Style(style.FontWeight(style.Bold), style.SingleLine(true))
				components.Text(row.summary).Style(style.FontSize(11), style.TextColor(colors.muted), style.SingleLine(true))
			})
			choiceSelect("Bind "+token.Name+" in "+lib.Name, func() string { return row.choice }, row.options, func(value string) {
				if value == libraryDefaultChoice {
					if row.bound {
						d.projectLibs.unbindToken(d.sh.tools, lib, token.Name)
					}
					return
				}
				d.projectLibs.bindTokens(d.sh.tools, lib, path, map[string]ble.BindingTarget{token.Name: {Token: value}})
			}, 140)
			d.literalBox(lib, path, token, key, row.binding, row.isLiteral)
		})
		if row.issue != "" {
			components.Text(row.issue).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
		} else if row.noTokens {
			components.Text(fmt.Sprintf("The design system has no %s token for this.", token.Type)).Style(style.FontSize(11), style.TextColor(colors.muted))
		}
	})
}

func (d *dashboard) literalBox(lib libraries.Vendored, path string, token ble.ContractToken, key string, binding ble.TokenBinding, isLiteral bool) {
	b := &d.projectLibs.bind
	if b.literals == nil {
		b.literals = map[string]*string{}
	}
	draft := b.literals[key]
	if draft == nil {
		text := ""
		if isLiteral {
			text = fmt.Sprint(binding.Value)
		}
		draft = &text
		b.literals[key] = draft
	}
	components.TextBox(bound(func() string { return *draft }, func(v string) { *draft = v }), components.TextBoxOptions{}).Label("Literal for " + token.Name + " in " + lib.Name).Placeholder("or a literal").OnSubmit(func() {
		if strings.TrimSpace(*draft) == "" {
			return
		}
		d.projectLibs.bindTokens(d.sh.tools, lib, path, map[string]ble.BindingTarget{token.Name: {Literal: *draft}})
	}).Style(style.Width(110))
}

func bindingSummary(token ble.ContractToken, bound, isToken bool, current string, doc *ble.Document) string {
	state := "default"
	switch {
	case isToken:
		state = "bound to " + current
	case bound:
		state = "literal"
	}
	value, err := doc.Eval("$"+token.Name, nil)
	if err != nil {
		return token.Type + " · " + state
	}
	return fmt.Sprintf("%s · %s · %v", token.Type, state, value)
}

// bindingPreview is a swatch for a colour token and a plain tile otherwise.
func bindingPreview(hex string) {
	colors := palette
	fill := colors.raised
	if hex != "" {
		fill = style.Hex(hex)
	}
	ui.Box().Style(style.Width(22), style.Height(22), style.Radius(5), style.Background(fill), style.BorderWidth(1), style.BorderColor(colors.border))
}

// choiceSelect is a drop-down of options that calls set when the person picks
// another one.
func choiceSelect(label string, value func() string, options []string, set func(string), minWidth float32) ui.Element {
	sel := components.Select(bound(value, set))
	sel.Trigger.Style(style.MinWidth(minWidth)).Label(label).Children(func() { ui.Text(live(value)).Style(style.SingleLine(true)) })
	sel.Popup(func(_ ui.Element) {
		for _, option := range options {
			sel.Item(option).Label(option).Children(func() { components.Text(option).Style(style.SingleLine(true)) })
		}
	})
	return sel.Trigger
}
