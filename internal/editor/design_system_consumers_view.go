package editor

// design_system_consumers_view.go offers, in the catalogue, the choice between
// changing a token only in its design system and in the project's designs that
// use it.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// tokenPrompt is the question or outcome shown above the tokens after a token
// is renamed or removed while other designs bind it.
type tokenPrompt struct {
	remove   bool
	from, to string
	uses     []toolhost.TokenUse
	message  string // an outcome or error; replaces the question
	failed   bool
}

func designName(path string) string { return strings.TrimSuffix(projects.ShortPath(path), ".ble") }

func designCount(n int) string {
	if n == 1 {
		return "1 design"
	}
	return fmt.Sprintf("%d designs", n)
}

func useSummary(uses []toolhost.TokenUse) string {
	parts := make([]string, len(uses))
	for i, use := range uses {
		parts[i] = fmt.Sprintf("%s (%d)", designName(use.FilePath), use.Nodes+use.Variables)
	}
	return strings.Join(parts, ", ")
}

func (a *editorApp) systemPath() string {
	if a.doc == nil {
		return ""
	}
	return a.doc.Path()
}

func (a *editorApp) consumerUses(token string) ([]toolhost.TokenUse, error) {
	consumers, err := appTools.SystemConsumers(a.systemPath())
	if err != nil {
		return nil, err
	}
	return toolhost.TokenUses(consumers, token), nil
}

// requestTokenRename renames a token at once when no other design binds it,
// else asks whether to rename it in those designs too.
func (a *editorApp) requestTokenRename(from, to string) error {
	if err := a.cv.Doc.Clone().RenameVariable(from, to); err != nil {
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
	err := a.catalogueEdit("Rename token", "rename-"+from, func(d *ble.Document) error { return d.RenameVariable(from, to) })
	if err != nil || !inConsumers {
		a.catalogue.prompt = nil
		return err
	}
	consumers, err := appTools.SystemConsumers(a.systemPath())
	if err != nil {
		a.catalogue.prompt = &tokenPrompt{message: "Renamed in this system only: " + err.Error(), failed: true}
		return nil //nolint:nilerr // the failure is shown in the catalogue prompt
	}
	changed, failed := appTools.RenameInConsumers(consumers, []toolhost.TokenRename{{From: from, To: to}})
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

func (a *editorApp) removeToken(name string) {
	err := a.catalogueEdit("Remove token", "", func(d *ble.Document) error {
		return d.ApplySystemOps([]ble.SystemOp{{Op: "removeToken", Name: name}})
	})
	if err != nil {
		message := strings.TrimPrefix(err.Error(), "operations[0] (removeToken): ")
		a.catalogue.prompt = &tokenPrompt{message: "Cannot remove $" + name + ": " + message, failed: true}
		return
	}
	a.catalogue.prompt = nil
}

func (a *editorApp) tokenPromptView() {
	prompt := a.catalogue.prompt
	if prompt == nil {
		return
	}
	p := appPalette()
	ui.Column().Key("token-prompt").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Padding(12), s.Background(p.panel), s.BorderWidth(1), s.BorderColor(p.border), s.Radius(6)).Children(func() {
		dismiss := func() { a.catalogue.prompt = nil }
		switch {
		case prompt.message != "":
			color := p.muted
			if prompt.failed {
				color = s.Palette.Danger
			}
			components.Text(prompt.message).Style(s.TextColor(color))
			ui.Row().Children(func() { components.Button("Dismiss", components.ButtonGhost).OnClick(dismiss) })
		case prompt.remove:
			components.Text("Remove $" + prompt.from + "?").Style(s.FontWeight(s.Bold))
			components.Text("Still used in " + useSummary(prompt.uses) + ". Those designs will show it as missing.").Style(s.TextColor(p.muted))
			ui.Row().Style(s.Gap(8)).Children(func() {
				components.Button("Remove token", components.ButtonPrimary).OnClick(func() { a.removeToken(prompt.from) })
				components.Button("Cancel", components.ButtonGhost).OnClick(dismiss)
			})
		default:
			components.Text("Rename $" + prompt.from + " to $" + prompt.to + "?").Style(s.FontWeight(s.Bold))
			components.Text("Used in " + useSummary(prompt.uses) + ".").Style(s.TextColor(p.muted))
			ui.Row().Style(s.Gap(8)).Children(func() {
				components.Button("Rename in "+designCount(len(prompt.uses))+" too", components.ButtonPrimary).OnClick(func() { _ = a.renameToken(prompt.from, prompt.to, true) })
				components.Button("Only in this system", components.ButtonSecondary).OnClick(func() { _ = a.renameToken(prompt.from, prompt.to, false) })
				components.Button("Cancel", components.ButtonGhost).OnClick(dismiss)
			})
			components.Text("Other designs keep working through the old name.").Style(s.FontSize(11), s.TextColor(p.muted))
		}
	})
}
