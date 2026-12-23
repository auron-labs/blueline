package editor

// design_system_consumers_view.go offers, in the catalogue, the choice between
// changing a token or mode only in its design system and in the project's
// designs that use it.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// consumerPrompt is the question or outcome the inspector shows after a token
// or mode is renamed or removed while other designs use it.
type consumerPrompt struct {
	title, detail, note string
	choices             []promptChoice
	message             string // an outcome or error; replaces the question
	failed              bool
}

// promptChoice is one way to go on; the first is the one suggested.
type promptChoice struct {
	label string
	run   func()
}

func renameOutcome(changed int, failed []toolhost.ConsumerFailure) *consumerPrompt {
	prompt := &consumerPrompt{message: "Renamed in " + textfmt.Count(changed, "design", "designs") + "."}
	for _, failure := range failed {
		prompt.failed = true
		prompt.message += fmt.Sprintf(" %s could not be changed: %s", designName(failure.FilePath), failure.Error)
	}
	return prompt
}

func designName(path string) string { return docpath.Title(projects.ShortPath(path)) }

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
	consumers, err := a.cv.sh.tools.SystemConsumers(a.systemPath())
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
	a.catalogue.prompt = renamePrompt("Rename $"+from+" to $"+to+"?", "Used in "+useSummary(uses)+".", "Other designs keep working through the old name.", len(uses), func(inConsumers bool) error {
		return a.renameToken(from, to, inConsumers)
	})
	return nil
}

// renamePrompt asks whether a rename in the system is to reach the designs
// that use the name too.
func renamePrompt(title, detail, note string, designs int, rename func(inConsumers bool) error) *consumerPrompt {
	return &consumerPrompt{title: title, detail: detail, note: note, choices: []promptChoice{
		{"Rename in " + textfmt.Count(designs, "design", "designs") + " too", func() { _ = rename(true) }},
		{"Only in this system", func() { _ = rename(false) }},
	}}
}

// opReason is why a design-system operation failed, without the operation's
// place in the list, which the message about it names itself.
func opReason(err error) string {
	if opErr, ok := errors.AsType[*ble.SystemOpError](err); ok {
		return opErr.Err.Error()
	}
	return err.Error()
}

// renameToken renames the token in this system and, when inConsumers is set,
// in the designs that import it: each is opened and changed in one undoable
// edit, saved with the editor's normal autosave.
func (a *editorApp) renameToken(from, to string, inConsumers bool) error {
	err := a.catalogueEdit("Rename token", "rename-"+from, func(d *ble.Document) error { return d.RenameVariable(from, to) })
	a.catalogue.prompt = nil
	if err != nil {
		return err
	}
	if a.catalogue.selected == (catalogueSelection{kindToken, from}) {
		a.catalogue.selected.name = to
	}
	if !inConsumers {
		return nil
	}
	consumers, err := a.cv.sh.tools.SystemConsumers(a.systemPath())
	if err != nil {
		a.catalogue.prompt = &consumerPrompt{message: "Renamed in this system only: " + err.Error(), failed: true}
		return nil //nolint:nilerr // the failure is shown in the catalogue prompt
	}
	changed, failed := a.cv.sh.tools.RenameInConsumers(consumers, []toolhost.TokenRename{{From: from, To: to}})
	a.catalogue.prompt = renameOutcome(len(changed), failed)
	return nil
}

// requestTokenRemoval removes a token at once when no other design binds it,
// else shows the designs that still would.
func (a *editorApp) requestTokenRemoval(name string) {
	uses, err := a.consumerUses(name)
	if err != nil {
		a.catalogue.prompt = &consumerPrompt{message: err.Error(), failed: true}
		return
	}
	if len(uses) == 0 {
		a.removeToken(name)
		return
	}
	a.catalogue.prompt = &consumerPrompt{
		title:   "Remove $" + name + "?",
		detail:  "Still used in " + useSummary(uses) + ". Those designs will show it as missing.",
		choices: []promptChoice{{"Remove token", func() { a.removeToken(name) }}},
	}
}

func (a *editorApp) removeToken(name string) {
	err := a.editSystem("Remove token", "", ble.SystemOp{Op: "removeToken", Name: name})
	if err != nil {
		a.catalogue.prompt = &consumerPrompt{message: "Cannot remove $" + name + ": " + opReason(err), failed: true}
		return
	}
	a.catalogue.prompt = nil
}

func (a *editorApp) consumerPromptView() {
	prompt := a.catalogue.prompt
	if prompt == nil {
		return
	}
	p := palette
	ui.Column().Key("consumer-prompt").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Padding(12), s.Background(p.panel), s.BorderWidth(1), s.BorderColor(p.border), s.Radius(6)).Children(func() {
		dismiss := func() { a.catalogue.prompt = nil }
		if prompt.message != "" {
			color := p.muted
			if prompt.failed {
				color = s.Palette.Danger
			}
			components.Text(prompt.message).Style(s.TextColor(color))
			ui.Row().Children(func() { components.Button("Dismiss", components.ButtonGhost).OnClick(dismiss) })
			return
		}
		components.Text(prompt.title).Style(s.FontWeight(s.Bold))
		components.Text(prompt.detail).Style(s.TextColor(p.muted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
			for i, choice := range prompt.choices {
				variant := components.ButtonSecondary
				if i == 0 {
					variant = components.ButtonPrimary
				}
				components.Button(choice.label, variant).OnClick(choice.run)
			}
			components.Button("Cancel", components.ButtonGhost).OnClick(dismiss)
		})
		if prompt.note != "" {
			components.Text(prompt.note).Style(s.FontSize(11), s.TextColor(p.muted))
		}
	})
}
