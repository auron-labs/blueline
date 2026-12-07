package editor

import (
	"slices"
	"strings"

	"github.com/auron-labs/mygo/ui"
)

// promptRecall tracks Up/Down stepping through the project's earlier messages
// in the composer.
type promptRecall struct {
	steps int    // how many messages back the composer shows; 0 when it holds the draft
	shown string // the text recall put in the composer, to tell when it was edited
	draft string // what the composer held before recall started
}

// sentPrompts returns the project's earlier requests, most recent first.
func (p *agentPanel) sentPrompts() []string {
	ordered := slices.Clone(p.conversations)
	slices.SortStableFunc(ordered, func(x, y *agentConversation) int { return y.updated.Compare(x.updated) })
	var prompts []string
	for _, conversation := range ordered {
		for _, message := range slices.Backward(conversation.messages) {
			if message.Role == "You" {
				prompts = append(prompts, requestText(message.Text))
			}
		}
	}
	return prompts
}

// requestText drops the selection, skill and attachment lines that startAgent
// appends to what the person typed.
func requestText(shown string) string {
	lines := strings.Split(shown, "\n")
	for len(lines) > 1 {
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, "Selection: ") && !strings.HasPrefix(last, "Skill: ") && !strings.HasPrefix(last, "Attached: ") {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// recallKey steps through earlier messages with Up and Down, as a shell does,
// when the caret is on the first (Up) or last (Down) line so that moving
// within a multi-line message still works.
func (a *editorApp) recallKey(k ui.TextKey) bool {
	if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) {
		return false
	}
	p := a.panel()
	r := &p.recall
	text := k.Text()
	if r.steps > 0 && text != r.shown {
		r.steps = 0
	}
	runes := []rune(text)
	caret := min(max(p.caret, 0), len(runes))
	prompts := p.sentPrompts()
	switch k.Key { //nolint:exhaustive // only Up and Down reach here
	case ui.KeyUp:
		if strings.Contains(string(runes[:caret]), "\n") || r.steps >= len(prompts) {
			return false
		}
		if r.steps == 0 {
			r.draft = text
		}
		r.steps++
		r.shown = prompts[r.steps-1]
	default:
		if r.steps == 0 || strings.Contains(string(runes[caret:]), "\n") {
			return false
		}
		r.steps--
		r.shown = r.draft
		if r.steps > 0 {
			r.shown = prompts[r.steps-1]
		}
	}
	k.SetText(r.shown)
	p.prompt = r.shown
	return true
}
