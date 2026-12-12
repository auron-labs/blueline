package editor

// library_contract_view.go: the catalogue's token contract section for a
// component library. Each contract token is backed by an ordinary variable
// whose value is the default.

import (
	"blueline/internal/ble"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func (a *editorApp) catalogueContract() {
	p := appPalette()
	a.catalogueHeading("Contract", "Tokens this library needs from a design system. Each is a variable here; its value is the default used when no design system is bound.", a.modeControls)
	ui.Row().Key("add-contract").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		components.TextBox(bound(func() string { return a.catalogue.contractName }, func(v string) { a.catalogue.contractName = v }), components.TextBoxOptions{}).Label("New contract token name").Placeholder("token name").Style(s.Width(200))
		a.catalogueSelect("New contract token type", func() string { return a.catalogue.newType }, ble.VariableTypes, func(value string) { a.catalogue.newType = value })
		components.Button("Add contract token", components.ButtonSecondary).OnClick(func() {
			if err := a.catalogueEdit("Add contract token", "", func(d *ble.Document) error {
				return d.AddContractToken(a.catalogue.contractName, a.catalogue.newType, "", nil)
			}); err == nil {
				a.catalogue.contractName = ""
			}
		})
	})
	for _, token := range a.contractTokens() {
		name := token.Name
		ui.Column().Key("contract-"+name).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Padding(16), s.Background(p.panel), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				components.Text("$"+name).Style(s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))
				a.catalogueSelect("Type "+name, func() string { return token.Type }, ble.VariableTypes, func(value string) {
					_ = a.catalogueEdit("Change contract token type", "", func(d *ble.Document) error { return d.RetypeContractToken(name, value) })
				})
				components.Button("Remove", components.ButtonGhost).Label("Remove " + name + " from contract").OnClick(func() {
					_ = a.catalogueEdit("Remove contract token", "", func(d *ble.Document) error { return d.RemoveContractToken(name, false) })
				})
				components.Button("Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
					_ = a.catalogueEdit("Delete contract token", "", func(d *ble.Document) error { return d.RemoveContractToken(name, true) })
				})
			})
			a.catalogueField("contract-note-"+name, "Description "+name, func() string {
				lib := a.cv.Doc.ComponentLibrary()
				if lib == nil || lib.ContractIndex(name) < 0 {
					return ""
				}
				return lib.Contract[lib.ContractIndex(name)].Description
			}, false, commitOnChange, func(value string) error {
				return a.catalogueEdit("Edit contract token description", "contract-"+name, func(d *ble.Document) error {
					lib := d.ComponentLibrary()
					lib.Contract[lib.ContractIndex(name)].Description = value
					return nil
				})
			})
			components.Text("Default value").Style(s.FontSize(11), s.TextColor(p.muted))
			a.tokenValueField(name, a.catalogueTheme(), token.Type == "color")
		})
	}
}

// contractTokens are the contract tokens the search finds.
func (a *editorApp) contractTokens() []ble.ContractToken {
	var out []ble.ContractToken
	if lib := a.cv.Doc.ComponentLibrary(); lib != nil {
		for _, token := range lib.Contract {
			if a.matches(token.Name, token.Type, token.Description) {
				out = append(out, token)
			}
		}
	}
	return out
}
