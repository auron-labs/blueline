package editor

// library_contract_view.go: the catalogue's token contract section for a
// component library. Each contract token is backed by an ordinary variable
// whose value is the default.

import (
	"blueline/internal/ble"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

func (a *editorApp) catalogueContract(c *ui.Context) {
	p := appPalette(c)
	lib := a.cv.Doc.ComponentLibrary()
	a.catalogueHeading(c, "Contract", "Tokens this library needs from a design system. Each is a variable here; its value is the default used when no design system is bound.")
	ui.Row(c.Key("add-contract")).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		components.TextBox(c, &a.catalogue.contractName, components.TextBoxOptions{}).Label("New contract token name").Placeholder("token name").Width(200)
		a.catalogueSelect(c, "New contract token type", a.catalogue.newType, ble.VariableTypes, func(value string) { a.catalogue.newType = value })
		components.Button(c, "Add contract token", components.ButtonSecondary).OnClick(func() {
			if err := a.catalogueEdit("Add contract token", "", func(d *ble.Document) error {
				return d.AddContractToken(a.catalogue.contractName, a.catalogue.newType, "", nil)
			}); err == nil {
				a.catalogue.contractName = ""
			}
		})
	})
	for _, token := range lib.Contract {
		if !a.matches(token.Name, token.Type, token.Description) {
			continue
		}
		name := token.Name
		ui.Column(c.Key("contract-"+name)).FillWidth().MinWidth(0).Gap(8).Padding(16).Background(p.panel).Radius(8).Border(1, p.border).Children(func() {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				components.Text(c, "$"+name).Bold().Grow(1).SingleLine()
				a.catalogueSelect(c, "Type "+name, token.Type, ble.VariableTypes, func(value string) {
					_ = a.catalogueEdit("Change contract token type", "", func(d *ble.Document) error { return d.RetypeContractToken(name, value) })
				})
				components.Button(c, "Remove", components.ButtonGhost).Label("Remove " + name + " from contract").OnClick(func() {
					_ = a.catalogueEdit("Remove contract token", "", func(d *ble.Document) error { return d.RemoveContractToken(name, false) })
				})
				components.Button(c, "Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
					_ = a.catalogueEdit("Delete contract token", "", func(d *ble.Document) error { return d.RemoveContractToken(name, true) })
				})
			})
			a.editCatalogueField(c, "contract-note-"+name, "Description "+name, token.Description, false, false, func(value string) error {
				return a.catalogueEdit("Edit contract token description", "contract-"+name, func(d *ble.Document) error {
					lib := d.ComponentLibrary()
					lib.Contract[lib.ContractIndex(name)].Description = value
					return nil
				})
			})
			components.Text(c, "Default value").FontSize(11).TextColor(p.muted)
			a.tokenValueField(c, name, a.catalogueTheme(), token.Type == "color")
		})
	}
}
