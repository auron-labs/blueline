package editor

// library_binding_view.go: the token-contract binding editor on the project's
// Libraries section. Each vendored library lists its contract tokens and what
// they are bound to in the project's design system; edits go through the
// library document's workspace so they are undoable and live.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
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

func loadVendoredDoc(lib projects.VendoredLibrary) (*ble.Document, error) {
	return toolhost.LoadDesign(lib.Path)
}

func (b *bindingEditor) doc(lib projects.VendoredLibrary) *ble.Document {
	if d := b.docs[lib.Slug]; d != nil {
		return d
	}
	d, err := loadVendoredDoc(lib)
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
func (b *bindingEditor) systemPath(lib projects.VendoredLibrary, doc *ble.Document) string {
	if path := b.system[lib.Slug]; path != "" {
		return path
	}
	if meta := doc.ComponentLibrary(); meta.BindingImport != nil && doc.Imports[meta.BindingImport.Alias] != "" {
		return ble.CanonicalDocumentPath(doc.ImportPath(meta.BindingImport.Alias))
	}
	if len(b.systems) == 1 {
		return ble.CanonicalDocumentPath(b.systems[0].Path)
	}
	return ""
}

func (b *bindingEditor) systemTitle(path string) string {
	for _, s := range b.systems {
		if ble.CanonicalDocumentPath(s.Path) == path {
			return s.Name
		}
	}
	return ""
}

// edit applies fn to the library's document and refreshes what depends on it.
func (l *projectLibraries) editLibrary(lib projects.VendoredLibrary, fn func(*ble.Workspace) error) {
	l.bind.err = ""
	if err := appTools.EditLibrary(lib.Path, fn); err != nil {
		l.bind.err = err.Error()
	}
	l.bind.reset()
}

func (l *projectLibraries) bindTokens(lib projects.VendoredLibrary, systemPath string, targets map[string]ble.BindingTarget) {
	l.editLibrary(lib, func(ws *ble.Workspace) error { return ws.BindContract(systemPath, targets) })
}

func (l *projectLibraries) unbindToken(lib projects.VendoredLibrary, token string) {
	l.editLibrary(lib, func(ws *ble.Workspace) error { return ws.UnbindContract(token) })
}

func (l *projectLibraries) autoMatch(lib projects.VendoredLibrary, doc *ble.Document, systemPath string) {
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

func (l *projectLibraries) acceptProposals(lib projects.VendoredLibrary, systemPath string, accepted []ble.BindingProposal) {
	targets := map[string]ble.BindingTarget{}
	for _, p := range accepted {
		targets[p.Contract] = ble.BindingTarget{Token: p.Token}
	}
	l.bindTokens(lib, systemPath, targets)
}

// bindingEditorView is the expandable binding editor of one vendored library.
func (d *dashboard) bindingEditorView(c *ui.Context, p projects.Project, lib projects.VendoredLibrary) {
	colors := appPalette(c)
	b := &d.projectLibs.bind
	b.refreshSystems(p)
	doc := b.doc(lib)
	if doc == nil {
		return
	}
	meta := doc.ComponentLibrary()
	path := b.systemPath(lib, doc)
	ui.Column(c.Key("bindings-"+lib.Slug)).FillWidth().Gap(10).Padding(12).Radius(8).Background(colors.panel).Border(1, colors.border).Children(func() {
		if len(b.systems) == 0 {
			components.Text(c, "This project has no design system. Create one, then bind this library's tokens to it.").Wrap().FontSize(12).TextColor(colors.muted)
		} else {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Design system").FontSize(12).TextColor(colors.muted)
				names := make([]string, len(b.systems))
				byName := map[string]string{}
				for i, s := range b.systems {
					names[i], byName[s.Name] = s.Name, ble.CanonicalDocumentPath(s.Path)
				}
				choiceSelect(c, "Design system for "+lib.Name, b.systemTitle(path), names, func(name string) {
					if b.system == nil {
						b.system = map[string]string{}
					}
					b.system[lib.Slug] = byName[name]
				})
				components.Button(c, "Auto-match", components.ButtonSecondary).Label("Auto-match " + lib.Name).Disabled(path == "").
					Tooltip("Propose bindings for the unbound tokens by name").OnClick(func() { d.projectLibs.autoMatch(lib, doc, path) })
			})
		}
		d.proposalsView(c, lib, path)
		var system *ble.Document
		if path != "" {
			system, _ = ble.OpenBindingSystem(path)
		}
		if len(meta.Contract) == 0 {
			components.Text(c, "This library's contract is empty; it needs nothing from a design system.").Wrap().FontSize(12).TextColor(colors.muted)
		}
		for _, token := range meta.Contract {
			d.bindingRow(c, lib, doc, system, path, token)
		}
		if b.err != "" {
			components.Text(c, b.err).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

func (d *dashboard) proposalsView(c *ui.Context, lib projects.VendoredLibrary, path string) {
	b := &d.projectLibs.bind
	proposals := b.proposals[lib.Slug]
	if len(proposals) == 0 {
		return
	}
	colors := appPalette(c)
	ui.Column(c.Key("proposals-" + lib.Slug)).FillWidth().Gap(6).Padding(10).Radius(6).Background(colors.raised).Children(func() {
		components.Text(c, "Proposed matches. Nothing is bound until you accept.").FontSize(12).Bold()
		for _, pr := range proposals {
			why := "same name"
			if pr.Reason == "alias" {
				why = "similar name"
			}
			ui.Row(c.Key("proposal-" + pr.Contract)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, fmt.Sprintf("$%s  →  %s", pr.Contract, pr.Token)).Grow(1).SingleLine()
				components.Text(c, why).FontSize(11).TextColor(colors.muted)
				components.Button(c, "Accept", components.ButtonSecondary).Label("Accept " + pr.Contract + " to " + pr.Token).OnClick(func() {
					d.projectLibs.acceptProposals(lib, path, []ble.BindingProposal{pr})
				})
			})
		}
		ui.Row(c).Gap(8).Children(func() {
			components.Button(c, "Accept all", components.ButtonPrimary).OnClick(func() { d.projectLibs.acceptProposals(lib, path, proposals) })
			components.Button(c, "Dismiss", components.ButtonGhost).OnClick(func() { delete(b.proposals, lib.Slug) })
		})
	})
}

func (d *dashboard) bindingRow(c *ui.Context, lib projects.VendoredLibrary, doc, system *ble.Document, path string, token ble.ContractToken) {
	colors := appPalette(c)
	meta := doc.ComponentLibrary()
	binding, bound := meta.Bindings[token.Name]
	alias := ""
	if meta.BindingImport != nil {
		alias = meta.BindingImport.Alias
	}
	current, isToken := binding.BoundToken(alias)
	choice := libraryDefaultChoice
	if isToken {
		choice = current
	}
	var options []string
	if system != nil {
		for _, name := range slices.Sorted(maps.Keys(system.Variables)) {
			if system.Variables[name].Type == token.Type && system.DesignSystem().Tokens[name].RenamedTo == "" {
				options = append(options, name)
			}
		}
	}
	if isToken && !slices.Contains(options, current) {
		options = append(options, current) // keep a missing token visible
	}
	options = append([]string{libraryDefaultChoice}, options...)
	issue := doc.BindingIssue(token.Name)
	key := lib.Slug + "/" + token.Name
	ui.Column(c.Key("binding-" + key)).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			bindingPreview(c, doc, token)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				components.Text(c, "$"+token.Name).Bold().SingleLine()
				components.Text(c, bindingSummary(token, bound, isToken, current, doc)).FontSize(11).TextColor(colors.muted).SingleLine()
			})
			choiceSelect(c, "Bind "+token.Name+" in "+lib.Name, choice, options, func(value string) {
				if value == libraryDefaultChoice {
					if bound {
						d.projectLibs.unbindToken(lib, token.Name)
					}
					return
				}
				d.projectLibs.bindTokens(lib, path, map[string]ble.BindingTarget{token.Name: {Token: value}})
			})
			d.literalBox(c, lib, path, token, key, binding, bound && !isToken)
		})
		if issue != "" {
			components.Text(c, issue).Wrap().FontSize(11).TextColor(c.Theme().Warning)
		} else if system != nil && len(options) == 1 && !bound {
			components.Text(c, fmt.Sprintf("The design system has no %s token for this.", token.Type)).FontSize(11).TextColor(colors.muted)
		}
	})
}

func (d *dashboard) literalBox(c *ui.Context, lib projects.VendoredLibrary, path string, token ble.ContractToken, key string, binding ble.TokenBinding, isLiteral bool) {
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
	box := components.TextBox(c, draft, components.TextBoxOptions{}).Label("Literal for " + token.Name + " in " + lib.Name).Placeholder("or a literal").Width(110)
	box.OnSubmit(func() {
		if strings.TrimSpace(*draft) == "" {
			return
		}
		d.projectLibs.bindTokens(lib, path, map[string]ble.BindingTarget{token.Name: {Literal: *draft}})
	})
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

// bindingPreview is a swatch for a colour token and a type tag otherwise.
func bindingPreview(c *ui.Context, doc *ble.Document, token ble.ContractToken) {
	colors := appPalette(c)
	value, err := doc.Eval("$"+token.Name, nil)
	hex, _ := value.(string)
	if err == nil && token.Type == "color" && strings.HasPrefix(hex, "#") && (len(hex) == 7 || len(hex) == 9) {
		ui.Box(c).Width(22).Height(22).Radius(5).Background(ui.Hex(hex)).Border(1, colors.border)
		return
	}
	ui.Box(c).Width(22).Height(22).Radius(5).Background(colors.raised).Border(1, colors.border)
}

// choiceSelect is a drop-down of options that calls set when the person picks
// another one.
func choiceSelect(c *ui.Context, label, value string, options []string, set func(string)) {
	sel := components.Select(c, &value)
	sel.Trigger.Label(label).MinWidth(140).Children(func() { components.Text(c, value).SingleLine() })
	sel.Popup(func(_ ui.Element) {
		for _, option := range options {
			sel.Item(option).Label(option).Children(func() { components.Text(c, option).SingleLine() })
		}
	})
	if sel.Trigger.Changed() {
		set(value)
	}
}
