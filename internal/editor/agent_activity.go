package editor

// Rendering of what the agent said and did during a turn.

import (
	"fmt"
	"maquette/internal/agent"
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
func agentSteps(c *ui.Context, steps []agentStep, key string, colors chromePalette) {
	for i := range steps {
		step := &steps[i]
		ui.Column(c.Key(fmt.Sprintf("%s-step-%d", key, i))).FillWidth().Gap(4).Children(func() {
			if step.call == nil {
				markdown.View(c, step.text, &agentMarkdown).FillWidth()
				return
			}
			glyph, tint := lucide.LoaderCircle(), colors.accent
			switch step.call.Status {
			case agent.ToolDone:
				glyph, tint = lucide.Check(), colors.success
			case agent.ToolFailed:
				glyph, tint = lucide.X(), c.Theme().Danger
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, glyph).Size(14, 14).TextColor(tint)
				components.Text(c, step.call.Label()).Grow(1).MinWidth(0).Wrap().FontSize(12).TextColor(colors.muted)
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

// agentCaption labels an agent message.
func agentCaption(c *ui.Context, colors chromePalette) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.Sparkles()).Size(14, 14).TextColor(colors.accent)
		components.Text(c, "Agent").FontSize(12).TextColor(colors.muted).Unselectable()
	})
}
