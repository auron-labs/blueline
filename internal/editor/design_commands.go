package editor

// design_commands.go offers the design passes in the composer's / menu and the
// canvas menu. The bundled passes.md defines what each pass does; the UI only
// names it and sends "/verb", with the selection when there is one.

import (
	"blueline/internal/ble"
	"strings"
)

type designCommand struct{ verb, label, hint string }

// designCommands are the verbs of passes.md, in its order.
var designCommands = []designCommand{
	{"critique", "Critique", "Review hierarchy and clarity"},
	{"audit", "Audit", "Check contrast, sizes and states"},
	{"smell", "Smell", "Find what looks generated"},
	{"polish", "Polish", "Fix spacing, alignment and consistency"},
	{"distill", "Distill", "Strip to what earns its place"},
	{"bolder", "Bolder", "Give a flat area more conviction"},
	{"quieter", "Quieter", "Tone it down without going generic"},
	{"typeset", "Typeset", "Rework type only"},
	{"recolor", "Recolor", "Rework colour only"},
	{"relayout", "Relayout", "Rework structure only"},
	{"deslop", "Deslop", "Remove what looks generated"},
	{"style", "Style", "Apply a named style"},
	{"stress", "Stress", "Try hard content and fix what breaks"},
	{"clarify", "Clarify", "Rewrite the words only"},
	{"states", "States", "Add empty, loading and error states"},
	{"adapt", "Adapt", "Rework for another size or platform"},
	{"variants", "Variants", "Build alternatives beside it"},
	{"redesign", "Redesign", "Replace the look, keep the content"},
	{"directions", "Explore directions", "Propose three looks to choose from"},
}

// canvasCommands are the passes the canvas menu lists for a selection;
// bolder and quieter follow them as a pair.
var canvasCommands = []string{"critique", "polish", "variants", "stress", "states", "adapt"}

// directionTilePrefix names the tiles the directions pass builds.
const directionTilePrefix = "Direction / "

func commandFor(verb string) designCommand {
	for _, c := range designCommands {
		if c.verb == verb {
			return c
		}
	}
	panic("unknown design command " + verb)
}

// commandChoices are the commands whose verb or label contains query.
// Explore directions is offered only while there is no look to follow.
func (a *editorApp) commandChoices(query string) []designCommand {
	query = strings.ToLower(query)
	var choices []designCommand
	for _, c := range designCommands {
		if c.verb == "directions" && (a.cv == nil || !lookUndecided(a.cv.Doc)) {
			continue
		}
		if strings.Contains(c.verb, query) || strings.Contains(strings.ToLower(c.label), query) {
			choices = append(choices, c)
		}
	}
	return choices
}

// lookUndecided reports that d has no design system, or one whose overview
// is still empty. An attached system that could not be loaded counts as
// decided, since its overview is unknown.
func lookUndecided(d *ble.Document) bool {
	owner := d
	if d.DesignSystem() == nil {
		if d.Blueline == nil || d.Blueline.DesignSystemAlias == "" {
			return true
		}
		owner = d.Library(d.Blueline.DesignSystemAlias)
	}
	return owner != nil && owner.DesignSystem() != nil && strings.TrimSpace(owner.DesignSystem().Overview) == ""
}

// chooseCommand starts the message with "/verb ", replacing a typed /query,
// and leaves the caret after it for an optional target.
func (a *editorApp) chooseCommand(c designCommand) {
	p := a.panel()
	edit := &promptEdit{text: "/" + c.verb + " "}
	if _, slash := p.slashQuery(); slash {
		edit.end = len([]rune(p.prompt))
	}
	p.completion, p.skillMenu, p.skillIndex = edit, false, 0
}

// designCommandsBlocked disables the canvas menu's commands while a request
// could not start.
func (a *editorApp) designCommandsBlocked() bool {
	p := a.panel()
	return p.running || p.discovering || p.pasting > 0 || a.agentBusyElsewhere()
}

// runDesignCommand sends request for the canvas selection at once. The
// message being written, with its attachments and skill, is kept for later.
func (a *editorApp) runDesignCommand(request string) {
	p := a.panel()
	a.sidebarTab, a.cv.showLayers = "Agent", true
	p.droppedSelection = ""
	prompt, attachments, skill, mentions := p.prompt, p.attachments, p.skill, p.mentions
	p.prompt, p.attachments, p.skill, p.mentions = request, nil, nil, nil
	a.startAgent()
	p.prompt, p.attachments, p.skill, p.mentions = prompt, attachments, skill, mentions
}

// directionTile is the name after "Direction / " when e is a top-level tile
// the directions pass built.
func directionTile(e *ble.Expanded) (string, bool) {
	if e.Parent != nil {
		return "", false
	}
	return strings.CutPrefix(e.Node.Name(), directionTilePrefix)
}
