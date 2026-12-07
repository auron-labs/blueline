package editor

// Token and cost figures in the Agent panel: the reply footer's text, the
// composer's meter and the popover behind it.

import (
	"blueline/internal/agent"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/ui"
)

// contextWarnAt is the share of the context window from which the meter
// turns to the warning colour.
const contextWarnAt = 0.8

// formatTokens is a token count as "950", "41.2k" or "1.2M".
func formatTokens(n int64) string {
	trim := func(v float64, unit string) string {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + unit
	}
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 999_950:
		return trim(float64(n)/1000, "k")
	}
	return trim(float64(n)/1e6, "M")
}

// formatCost is a cost as "$0.31" for dollars, or the amount and currency
// code otherwise. Anything under a cent shows as "<$0.01" rather than zero.
func formatCost(cost float64, currency string) string {
	prefix, suffix := "", " "+currency
	if currency == "USD" {
		prefix, suffix = "$", ""
	}
	amount := fmt.Sprintf("%.2f", cost)
	if cost > 0 && cost < 0.01 {
		amount = "<" + prefix + "0.01"
		return amount + suffix
	}
	return prefix + amount + suffix
}

// replyFooterText is what the footer shows beside the copy button: when the
// message was sent, then the tokens and cost the provider reported.
func replyFooterText(message *agentMessage, when string) string {
	var parts []string
	if !message.at.IsZero() {
		parts = append(parts, when)
	}
	if tokens := message.usage.InputTokens + message.usage.OutputTokens; tokens > 0 {
		parts = append(parts, formatTokens(tokens)+" tokens")
	}
	if message.usage.Currency != "" {
		parts = append(parts, formatCost(message.usage.Cost, message.usage.Currency))
	}
	return strings.Join(parts, " · ")
}

// contextShare is how full the context window is, from 0 to 1, or false when
// the provider reports no window.
func contextShare(u agent.Usage) (float64, bool) {
	if u.ContextSize <= 0 {
		return 0, false
	}
	return math.Min(float64(u.ContextUsed)/float64(u.ContextSize), 1), true
}

// meterLabel names what the meter shows, or "" when there is nothing to show:
// the context's fullness when the window is known, else the tokens used.
func meterLabel(u agent.Usage) string {
	if share, ok := contextShare(u); ok {
		return fmt.Sprintf("Context %d%% full", int(math.Round(share*100)))
	}
	if tokens := u.InputTokens + u.OutputTokens; tokens > 0 {
		return formatTokens(tokens) + " tokens used"
	}
	return ""
}

// usageMeter is the composer's context meter, a button that opens the usage
// popover. It is invalid when no usage has been reported.
func (a *editorApp) usageMeter(c *ui.Context, colors agentPalette, usage agent.Usage) ui.Element {
	p := a.panel()
	label := meterLabel(usage)
	if label == "" {
		p.usageOpen = false
		return ui.Element{}
	}
	meter := components.Button(c.Key("agent-usage"), "", components.ButtonGhost).Label(label).Height(24).Padding(0, 5).Radius(6).MinWidth(24).Background(colors.raised)
	meter.Children(func() {
		share, ok := contextShare(usage)
		if !ok {
			components.Text(c, formatTokens(usage.InputTokens+usage.OutputTokens)).FontSize(12).FontWeight(500).TextColor(colors.secondary).SingleLine()
			return
		}
		tint := colors.secondary
		if share >= contextWarnAt {
			tint = colors.warning
		}
		ui.Box(c).Size(14, 14).Draw(func(painter *ui.Painter, r ui.Rect) {
			const width = 2
			cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, (r.W-width)/2
			var track ui.Path
			track.Circle(cx, cy, radius)
			painter.StrokePath(&track, width, colors.outline)
			if share <= 0 {
				return
			}
			var arc ui.Path
			if share >= 1 {
				arc.Circle(cx, cy, radius)
			} else {
				ringArc(&arc, cx, cy, radius, share)
			}
			painter.StrokePath(&arc, width, tint)
		})
	})
	meter.OnClick(func() { p.usageOpen = !p.usageOpen })
	return meter
}

// ringArc adds a clockwise arc from twelve o'clock covering share of the
// circle, as one cubic Bezier per quarter turn.
func ringArc(path *ui.Path, cx, cy, radius float32, share float64) {
	sweep := share * 2 * math.Pi
	point := func(a float64) (float32, float32) {
		return cx + radius*float32(math.Cos(a)), cy + radius*float32(math.Sin(a))
	}
	start := -math.Pi / 2
	x, y := point(start)
	path.MoveTo(x, y)
	steps := int(math.Ceil(sweep / (math.Pi / 2)))
	delta := sweep / float64(steps)
	k := float32(4.0/3*math.Tan(delta/4)) * radius
	for i := range steps {
		a, b := start+float64(i)*delta, start+float64(i+1)*delta
		x0, y0 := point(a)
		x1, y1 := point(b)
		path.CubeTo(x0-k*float32(math.Sin(a)), y0+k*float32(math.Cos(a)), x1+k*float32(math.Sin(b)), y1-k*float32(math.Cos(b)), x1, y1)
	}
}

// usageMenu opens upward from the meter's end of the composer. It lists only
// what the provider reported.
func (a *editorApp) usageMenu(c *ui.Context, meter, composer ui.Element, usage agent.Usage) {
	p := a.panel()
	colors, agentColors := appPalette(c), appAgentPalette(c)
	share, hasContext := contextShare(usage)
	ui.PopoverBase(c, meter, &p.usageOpen, func(panel ui.Element) {
		panel.AttachTo(composer, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 4, 0)
		panel.Column().Width(248).Padding(12).Gap(12).Radius(10).Border(1, colors.strong).Background(colors.panel).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4))
		panel.Children(func() {
			if hasContext {
				tint := agentColors.secondary
				if share >= contextWarnAt {
					tint = agentColors.warning
				}
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						components.Text(c, "Context").FontSize(13).FontWeight(500).TextColor(agentColors.text)
						usageValue(c, fmt.Sprintf("%d%%", int(math.Round(share*100))), agentColors).Grow(1)
					})
					ui.Row(c).FillWidth().Height(4).Radius(2).Background(agentColors.raised).Clip().Children(func() {
						ui.Column(c).FillHeight().WidthPercent(float32(share * 100)).Radius(2).Background(tint)
					})
					components.Text(c, fmt.Sprintf("%s of %s tokens", formatTokens(usage.ContextUsed), formatTokens(usage.ContextSize))).FontSize(12).FontWeight(500).TextColor(agentColors.muted)
				})
			}
			rows := usageRows(usage)
			if hasContext && len(rows) > 0 {
				ui.Column(c).FillWidth().Height(1).Background(agentColors.line)
			}
			if len(rows) > 0 {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					components.Text(c, "This conversation").FontSize(12).FontWeight(500).TextColor(agentColors.muted)
					for _, row := range rows {
						ui.Row(c.Key(row[0])).FillWidth().Height(20).AlignItems(ui.Center).Children(func() {
							components.Text(c, row[0]).FontSize(13).TextColor(agentColors.secondary)
							usageValue(c, row[1], agentColors).Grow(1)
						})
					}
				})
			}
		})
	})
}

// usageRows are the label and value of each conversation total that was reported.
func usageRows(u agent.Usage) [][2]string {
	var rows [][2]string
	if u.InputTokens > 0 {
		rows = append(rows, [2]string{"Tokens in", formatTokens(u.InputTokens)})
	}
	if u.OutputTokens > 0 {
		rows = append(rows, [2]string{"Tokens out", formatTokens(u.OutputTokens)})
	}
	if u.Currency != "" {
		rows = append(rows, [2]string{"Cost", formatCost(u.Cost, u.Currency)})
	}
	return rows
}

// usageValue is a right-aligned figure in the popover.
func usageValue(c *ui.Context, text string, colors agentPalette) ui.Element {
	return components.Text(c, text).Font(monoFont).FontSize(12).FontWeight(500).TextColor(colors.text).TextAlign(ui.End).SingleLine()
}
