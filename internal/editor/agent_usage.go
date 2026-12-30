package editor

// Token and cost figures in the Agent panel: the reply footer's text, the
// composer's meter and the popover behind it.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/textfmt"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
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
func replyFooterText(message *agentchat.Message, when string) string {
	var parts []string
	if !message.At.IsZero() {
		parts = append(parts, when)
	}
	if tokens := message.Usage.InputTokens + message.Usage.OutputTokens; tokens > 0 {
		parts = append(parts, formatTokens(tokens)+" tokens")
	}
	if message.Usage.Currency != "" {
		parts = append(parts, formatCost(message.Usage.Cost, message.Usage.Currency))
	}
	return strings.Join(parts, " · ")
}

// contextShare is how full the context window is, from 0 to 1, or false when
// the provider reports no window.
func contextShare(u agent.Usage) (float64, bool) {
	if u.ContextSize <= 0 {
		return 0, false
	}
	return min(float64(u.ContextUsed)/float64(u.ContextSize), 1), true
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

func (p *agentPanel) conversationUsage() agent.Usage {
	return p.conversation().TotalUsage(p.turn.Usage)
}

// usageMeter is the composer's context meter, a button that opens the usage
// popover. It shows only once usage has been reported.
func (a *editorApp) usageMeter(colors agentPalette) {
	p := a.panel()
	ui.DynamicOn(live(p.conversationUsage), func(usage agent.Usage) {
		label := meterLabel(usage)
		if label == "" {
			p.usageOpen = false
			return
		}
		meter := components.Button("", components.ButtonGhost).Key("agent-usage").Label(label).Style(s.Height(24), s.Padding(0, 5), s.Radius(6), s.MinWidth(24), s.NoShrink(true), s.Background(colors.raised))
		meter.Children(func() {
			share, ok := contextShare(usage)
			if !ok {
				components.Text(formatTokens(usage.InputTokens+usage.OutputTokens)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(colors.secondary), s.SingleLine(true))
				return
			}
			tint := colors.secondary
			if share >= contextWarnAt {
				tint = colors.warning
			}
			ui.Box().Style(s.Width(14), s.Height(14)).Draw(func(painter *ui.Painter, r ui.Rect) {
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
	})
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

// usageMenu opens upward from the composer's end. It lists only
// what the provider reported.
func (p *agentPanel) usageMenu(composer ui.Element) {
	colors := palette
	open := bound(func() bool { return p.usageOpen }, func(v bool) { p.usageOpen = v })
	// Anchored to the composer, a press inside it outside the meter leaves the menu open.
	ui.PopoverBase(composer, open, func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(s.Width(248), s.Padding(12), s.Gap(12), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.strong), s.Background(colors.panel), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .4)}))
		ui.DynamicOn(live(p.conversationUsage), func(usage agent.Usage) {
			share, hasContext := contextShare(usage)
			if hasContext {
				tint := agentColors.secondary
				if share >= contextWarnAt {
					tint = agentColors.warning
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						components.Text("Context").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(agentColors.text))
						usageValue(textfmt.Percent(share), agentColors).Style(s.Grow(1))
					})
					ui.Row().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(agentColors.raised), s.Overflow(s.Clip)).Children(func() {
						ui.Column().Style(s.Height(s.Fill), s.Width(s.Percent(float32(share*100))), s.Radius(2), s.Background(tint))
					})
					components.Text(fmt.Sprintf("%s of %s tokens", formatTokens(usage.ContextUsed), formatTokens(usage.ContextSize))).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(agentColors.muted))
				})
			}
			rows := usageRows(usage)
			if hasContext && len(rows) > 0 {
				ui.Column().Style(s.Width(s.Fill), s.Height(1), s.Background(agentColors.line))
			}
			if len(rows) > 0 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					components.Text("This conversation").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(agentColors.muted))
					for _, row := range rows {
						ui.Row().Key(row[0]).Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center)).Children(func() {
							components.Text(row[0]).Style(s.FontSize(13), s.TextColor(agentColors.secondary))
							usageValue(row[1], agentColors).Style(s.Grow(1))
						})
					}
				})
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 4})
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
func usageValue(text string, colors agentPalette) ui.Element {
	return components.Text(text).Style(s.Font(monoFont), s.FontSize(12), s.FontWeight(500), s.TextColor(colors.text), s.TextAlign(s.End), s.SingleLine(true))
}
