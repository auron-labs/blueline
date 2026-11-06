package editor

// design_system_consumers_view.go offers, in the catalogue, the choice between
// changing a token only in its design system and in the project's designs that
// use it.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
)

// tokenPrompt is the question or outcome shown above the tokens after a token
// is renamed or removed while other designs bind it.
type tokenPrompt struct {
	remove   bool
	from, to string
	uses     []tokenUse
	message  string // an outcome or error; replaces the question
	failed   bool
}

// designCount is "1 design" or "N designs".
func designCount(n int) string {
	if n == 1 {
		return "1 design"
	}
	return fmt.Sprintf("%d designs", n)
}

// useSummary names the designs and how many places each binds the token.
func useSummary(uses []tokenUse) string {
	parts := make([]string, len(uses))
	for i, use := range uses {
		parts[i] = fmt.Sprintf("%s (%d)", designName(use.FilePath), use.Nodes+use.Variables)
	}
	return strings.Join(parts, ", ")
}

// systemPath is the file of the design system being edited.
func (a *editorApp) systemPath() string {
	if a.doc == nil {
		return ""
	}
	return a.doc.Path()
}

// consumerUses lists the project designs that bind the token of this system.
func (a *editorApp) consumerUses(token string) ([]tokenUse, error) {
	consumers, err := appTools.systemConsumers(a.systemPath())
	if err != nil {
		return nil, err
	}
	return tokenUses(consumers, token), nil
}

// requestTokenRename renames a token at once when no other design binds it,
// else asks whether to rename it in those designs too.
func (a *editorApp) requestTokenRename(from, to string) error {
	if err := a.sess.doc.Clone().RenameVariable(from, to); err != nil {
		return err
	}
	uses, err := a.consumerUses(from)
	if err != nil {
		return err
	}
	if len(uses) == 0 {
		return a.renameToken(from, to, false)
	}
	a.catalogue.prompt = &tokenPrompt{from: from, to: to, uses: uses}
	return nil
}

// renameToken renames the token in this system and, when inConsumers is set,
// in the designs that import it: each is opened and changed in one undoable
// edit, saved with the editor's normal autosave.
func (a *editorApp) renameToken(from, to string, inConsumers bool) error {
	err := a.catalogueEdit("Rename token", "rename-"+from, func(d *pen.Document) error { return d.RenameVariable(from, to) })
	if err != nil || !inConsumers {
		a.catalogue.prompt = nil
		return err
	}
	consumers, err := appTools.systemConsumers(a.systemPath())
	if err != nil {
		a.catalogue.prompt = &tokenPrompt{message: "Renamed in this system only: " + err.Error(), failed: true}
		return nil
	}
	changed, failed := appTools.renameInConsumers(nil, consumers, []tokenRename{{from, to}})
	prompt := &tokenPrompt{message: "Renamed in " + designCount(len(changed)) + "."}
	if len(failed) > 0 {
		prompt.failed = true
		prompt.message += fmt.Sprintf(" %s could not be changed: %s", designName(failed[0].FilePath), failed[0].Error)
	}
	a.catalogue.prompt = prompt
	return nil
}

// requestTokenRemoval removes a token at once when no other design binds it,
// else shows the designs that still would.
func (a *editorApp) requestTokenRemoval(name string) {
	uses, err := a.consumerUses(name)
	if err != nil {
		a.catalogue.prompt = &tokenPrompt{message: err.Error(), failed: true}
		return
	}
	if len(uses) == 0 {
		a.removeToken(name)
		return
	}
	a.catalogue.prompt = &tokenPrompt{remove: true, from: name, uses: uses}
}

// removeToken removes the token from this system; designs are not changed.
func (a *editorApp) removeToken(name string) {
	err := a.catalogueEdit("Remove token", "", func(d *pen.Document) error {
		return d.ApplySystemOps([]pen.SystemOp{{Op: "removeToken", Name: name}})
	})
	if err != nil {
		message := strings.TrimPrefix(err.Error(), "operations[0] (removeToken): ")
		a.catalogue.prompt = &tokenPrompt{message: "Cannot remove $" + name + ": " + message, failed: true}
		return
	}
	a.catalogue.prompt = nil
}

// tokenPromptView shows the pending question or outcome above the token tables.
func (a *editorApp) tokenPromptView(c *ui.Context) {
	prompt := a.catalogue.prompt
	if prompt == nil {
		return
	}
	p := appPalette(c)
	ui.Column(c.Key("token-prompt")).FillWidth().MinWidth(0).Gap(8).Padding(12).Background(p.panel).Border(1, p.border).Radius(6).Children(func() {
		dismiss := func() { a.catalogue.prompt = nil }
		switch {
		case prompt.message != "":
			color := p.muted
			if prompt.failed {
				color = c.Theme().Danger
			}
			components.Text(c, prompt.message).Wrap().TextColor(color)
			ui.Row(c).Children(func() { components.Button(c, "Dismiss", components.ButtonGhost).OnClick(dismiss) })
		case prompt.remove:
			components.Text(c, "Remove $"+prompt.from+"?").Bold()
			components.Text(c, "Still used in "+useSummary(prompt.uses)+". Those designs will show it as missing.").Wrap().TextColor(p.muted)
			ui.Row(c).Gap(8).Children(func() {
				components.Button(c, "Remove token", components.ButtonPrimary).OnClick(func() { a.removeToken(prompt.from) })
				components.Button(c, "Cancel", components.ButtonGhost).OnClick(dismiss)
			})
		default:
			components.Text(c, "Rename $"+prompt.from+" to $"+prompt.to+"?").Bold()
			components.Text(c, "Used in "+useSummary(prompt.uses)+".").Wrap().TextColor(p.muted)
			ui.Row(c).Gap(8).Children(func() {
				components.Button(c, "Rename in "+designCount(len(prompt.uses))+" too", components.ButtonPrimary).OnClick(func() { a.renameToken(prompt.from, prompt.to, true) })
				components.Button(c, "Only in this system", components.ButtonSecondary).OnClick(func() { a.renameToken(prompt.from, prompt.to, false) })
				components.Button(c, "Cancel", components.ButtonGhost).OnClick(dismiss)
			})
			components.Text(c, "Other designs keep working through the old name.").FontSize(11).TextColor(p.muted)
		}
	})
}
