package editor

// Rendering of what the agent said and did during a turn.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const (
	errorPreviewLines = 3
	errorPreviewChars = 240
)

// agentSteps lists the agent's messages and tool calls in order. A failed
// call shows its error, collapsed to a preview when it is long.
func (a *editorApp) agentSteps(c *ui.Context, steps []agentStep, key string, colors agentPalette, md *markdown.Options) {
	for i := range steps {
		step := &steps[i]
		ui.Column(c.Key(fmt.Sprintf("%s-step-%d", key, i))).FillWidth().Gap(4).Children(func() {
			if step.call == nil {
				text, _ := linkDesigns(step.text, a.nav.designs, false)
				markdown.View(c, text, md).FillWidth()
				return
			}
			glyph, tint, label := lucide.LoaderCircle(), colors.accent, colors.text
			switch step.call.Status {
			case agent.ToolDone:
				glyph, tint, label = lucide.Check(), colors.muted, colors.secondary
			case agent.ToolFailed:
				glyph, tint, label = lucide.X(), c.Theme().Danger, colors.secondary
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, glyph).Size(12, 12).TextColor(tint)
				components.Text(c, step.call.Label()).Font(monoFont).Grow(1).MinWidth(0).Wrap().FontSize(12).TextColor(label)
			})
			if step.call.Status != agent.ToolFailed {
				return
			}
			details := step.call.Error
			if details == "" {
				details = "The tool call failed."
			}
			preview, clipped := errorPreview(details)
			if step.expanded || !clipped {
				preview = details
			}
			components.Text(c, preview).Wrap().FontSize(11).TextColor(c.Theme().Danger)
			if clipped {
				label := "Show details"
				if step.expanded {
					label = "Show less"
				}
				components.Button(c, label, components.ButtonSecondary).Label(label + " for " + step.call.Label()).OnClick(func() { step.expanded = !step.expanded })
			}
		})
	}
}

func errorPreview(details string) (string, bool) {
	lines := strings.Split(details, "\n")
	preview := strings.Join(lines[:min(len(lines), errorPreviewLines)], "\n")
	clipped := len(lines) > errorPreviewLines
	if len(preview) > errorPreviewChars {
		preview, clipped = strings.ToValidUTF8(preview[:errorPreviewChars], ""), true
	}
	if clipped {
		preview += "…"
	}
	return preview, clipped
}
