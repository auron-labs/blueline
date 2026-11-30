package editor

import (
	"github.com/auron-labs/mygo-framework/v2/onevra/theme"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// chromePalette is the app's colours, the Blueline design system's tokens:
// bg is color.surface.page, muted color.text.secondary, tertiary
// color.text.tertiary, strong color.border.strong and subtle
// color.accent.subtle, and success, danger and warning color.status.*.
type chromePalette struct {
	bg, panel, raised, border, strong, text, muted, tertiary, accent, subtle, success, danger, warning, canvas, selected ui.Color
}

func appPalette(c *ui.Context) chromePalette {
	t := c.Theme()
	p := chromePalette{
		bg: t.Background, panel: ui.Hex("#FFFFFF"), raised: t.Surface, border: t.Border, strong: ui.Hex("#B4BAC6"),
		text: t.Text, muted: t.TextMuted, tertiary: ui.Hex("#6B7280"), accent: t.Accent, canvas: ui.Hex("#E5E7EB"), selected: t.Selection,
		subtle: ui.Hex("#E4EBFF"), success: ui.Hex("#14944F"), danger: ui.Hex("#D93636"), warning: ui.Hex("#B7790F"),
	}
	if t.Dark {
		p.panel, p.strong, p.tertiary, p.canvas = ui.Hex("#141416"), ui.Hex("#34343A"), ui.Hex("#8A8A92"), ui.Hex("#1A1A1D")
		p.subtle, p.success, p.danger, p.warning = ui.Hex("#1B2747"), ui.Hex("#3DD68C"), ui.Hex("#FF6B6B"), ui.Hex("#F5B547")
	}
	return p
}

// monoFont is the family of code-like text: tool names, paths and times.
const monoFont = "JetBrains Mono, monospace"

// agentGreys are the nine hand-set neutrals of the Agent tab in the dark
// appearance. They sit outside the design system's tokens.
var agentGreys = struct{ inset, bg, raised, line, outline, faint, muted, secondary, text ui.Color }{
	inset: ui.Hex("#0E0E10"), bg: ui.Hex("#141416"), raised: ui.Hex("#1E1E21"), line: ui.Hex("#26262A"),
	outline: ui.Hex("#34343A"), faint: ui.Hex("#5E5E66"), muted: ui.Hex("#82828A"), secondary: ui.Hex("#A1A1A9"), text: ui.Hex("#EDEDEF"),
}

// agentPalette is the colours of the Agent tab's body. The dark appearance
// uses agentGreys; the light one keeps the chrome's token colours.
type agentPalette struct {
	bg        ui.Color // panel body
	inset     ui.Color // message field card
	raised    ui.Color // user message, current row, permission card
	line      ui.Color // dividers
	outline   ui.Color // card and button outlines
	text      ui.Color
	secondary ui.Color // quieter text and icons
	muted     ui.Color // labels and placeholders
	faint     ui.Color // disabled controls
	primary   ui.Color // send and allow buttons
	onPrimary ui.Color
	warning   ui.Color
	accent    ui.Color
}

func appAgentPalette(c *ui.Context) agentPalette {
	p, t := appPalette(c), c.Theme()
	if t.Dark {
		g := agentGreys
		return agentPalette{
			bg: g.bg, inset: g.inset, raised: g.raised, line: g.line, outline: g.outline,
			text: g.text, secondary: g.secondary, muted: g.muted, faint: g.faint,
			primary: g.text, onPrimary: g.inset, warning: ui.Hex("#F5B547"), accent: p.accent,
		}
	}
	return agentPalette{
		bg: p.panel, inset: p.bg, raised: p.raised, line: p.border, outline: p.border,
		text: p.text, secondary: p.muted, muted: p.muted, faint: p.muted,
		primary: p.accent, onPrimary: t.AccentText, warning: ui.Hex("#B7790F"), accent: p.accent,
	}
}

func appearanceTheme(c *ui.Context) *ui.Theme {
	switch appPrefs.Appearance {
	case "dark":
		c.SetTheme(ui.DarkTheme())
	case "light":
		c.SetTheme(ui.LightTheme())
	}
	t := theme.Onevra(c)
	if t.Dark {
		t.Background, t.Surface = ui.Hex("#0E0E10"), ui.Hex("#1E1E21")
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#26262A"), ui.Hex("#34343A")
		t.Border, t.Text, t.TextMuted = ui.Hex("#26262A"), ui.Hex("#EDEDEF"), ui.Hex("#A1A1A9")
	} else {
		t.Background, t.Surface = ui.Hex("#F6F7F9"), ui.Hex("#E8EBF1")
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#DDE1E8"), ui.Hex("#CBD1DB")
		t.Border, t.Text, t.TextMuted = ui.Hex("#CBD1DB"), ui.Hex("#12151B"), ui.Hex("#566070")
	}
	if t.Dark {
		t.Accent, t.AccentHover, t.AccentPressed = ui.Hex("#4C7DFF"), ui.Hex("#6B93FF"), ui.Hex("#3A68E6")
	} else {
		t.Accent, t.AccentHover, t.AccentPressed = ui.Hex("#2F5FE8"), ui.Hex("#2450CC"), ui.Hex("#1F44B3")
	}
	t.AccentText, t.Selection, t.Focus = ui.Hex("#FFFFFF"), t.Accent.Alpha(.2), t.Accent.Alpha(.8)
	t.Font, t.FontSize, t.Radius = "Inter", 12*c.Preferences().TextScale, 6
	if t.FontSize <= 0 {
		t.FontSize = 12
	}
	if c.Preferences().HighContrast {
		t.Border = t.Border.Mix(t.Text, .45)
		t.TextMuted = t.TextMuted.Mix(t.Text, .4)
	}
	return t
}

func setAppearance(appearance string) {
	appPrefs.Appearance = appearance
	mygo.Theme.SetSource(mygo.ThemeSource(appearance))
	appPrefs.save()
}
