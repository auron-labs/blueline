package editor

import (
	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/theme"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// chromePalette is the app's colours, the Blueline design system's tokens:
// bg is color.surface.page, muted color.text.secondary, tertiary
// color.text.tertiary, strong color.border.strong and subtle
// color.accent.subtle, accentText color.accent.text, and success, danger and
// warning color.status.*.
type chromePalette struct {
	bg, panel, raised, border, strong, text, muted, tertiary, accent, subtle, success, danger, warning, canvas, selected, accentText s.Color
}

// palette holds the chrome's colours as theme tokens: each pair of light and
// dark values is chosen as it paints, so a style given one follows the
// appearance without a binding.
var palette = func() chromePalette {
	pair := s.LightDark
	return chromePalette{
		bg: s.Palette.Background, panel: pair(s.Hex("#FFFFFF"), s.Hex("#141416")), raised: s.Palette.Surface, border: s.Palette.Border,
		strong: pair(s.Hex("#B4BAC6"), s.Hex("#34343A")), text: s.Palette.Text, muted: s.Palette.TextMuted,
		tertiary: pair(s.Hex("#6B7280"), s.Hex("#8A8A92")), accent: s.Palette.Accent, canvas: pair(s.Hex("#E5E7EB"), s.Hex("#1A1A1D")),
		selected: s.Palette.Selection, subtle: pair(s.Hex("#E4EBFF"), s.Hex("#1B2747")), success: pair(s.Hex("#14944F"), s.Hex("#3DD68C")),
		danger: pair(s.Hex("#D93636"), s.Hex("#FF6B6B")), warning: pair(s.Hex("#B7790F"), s.Hex("#F5B547")),
		accentText: pair(s.Hex("#2F5FE8"), s.Hex("#6F8DD8")),
	}
}()

func appPalette() chromePalette { return palette }

// monoFont is the family of code-like text: tool names, paths and times.
const monoFont = "JetBrains Mono, monospace"

// agentGreys are the nine hand-set neutrals of the Agent tab in the dark
// appearance. They sit outside the design system's tokens.
var agentGreys = struct{ inset, bg, raised, line, outline, faint, muted, secondary, text s.Color }{
	inset: s.Hex("#0E0E10"), bg: s.Hex("#141416"), raised: s.Hex("#1E1E21"), line: s.Hex("#26262A"),
	outline: s.Hex("#34343A"), faint: s.Hex("#5E5E66"), muted: s.Hex("#82828A"), secondary: s.Hex("#A1A1A9"), text: s.Hex("#EDEDEF"),
}

// agentPalette is the colours of the Agent tab's body. The dark appearance
// uses agentGreys; the light one keeps the chrome's token colours.
type agentPalette struct {
	bg        s.Color // panel body
	inset     s.Color // message field card
	raised    s.Color // user message, current row, permission card
	line      s.Color // dividers
	outline   s.Color // card and button outlines
	text      s.Color
	secondary s.Color // quieter text and icons
	muted     s.Color // labels and placeholders
	faint     s.Color // disabled controls
	primary   s.Color // send and allow buttons
	onPrimary s.Color
	warning   s.Color
	accent    s.Color
}

var agentColors = func() agentPalette {
	pair, g := s.LightDark, agentGreys
	return agentPalette{
		bg: pair(s.Hex("#FFFFFF"), g.bg), inset: pair(s.Palette.Background, g.inset), raised: pair(s.Palette.Surface, g.raised),
		line: pair(s.Palette.Border, g.line), outline: pair(s.Palette.Border, g.outline),
		text: pair(s.Palette.Text, g.text), secondary: pair(s.Palette.TextMuted, g.secondary), muted: pair(s.Palette.TextMuted, g.muted),
		faint: pair(s.Palette.TextMuted, g.faint), primary: pair(s.Palette.Accent, g.text), onPrimary: pair(s.Palette.AccentText, g.inset),
		warning: pair(s.Hex("#B7790F"), s.Hex("#F5B547")), accent: s.Palette.Accent,
	}
}()

func appAgentPalette() agentPalette { return agentColors }

// chromeTheme is the theme of one appearance, Onevra's palette in the chrome's
// own colours, following the desktop's text scale and higher contrast.
func chromeTheme(dark bool, prefs ui.Preferences) *ui.Theme {
	t := theme.Palette(dark)
	if dark {
		t.Background, t.Surface = s.Hex("#0E0E10"), s.Hex("#1E1E21")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#26262A"), s.Hex("#34343A")
		t.Border, t.Text, t.TextMuted = s.Hex("#26262A"), s.Hex("#EDEDEF"), s.Hex("#A1A1A9")
		t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#4C7DFF"), s.Hex("#6B93FF"), s.Hex("#3A68E6")
	} else {
		t.Background, t.Surface = s.Hex("#F6F7F9"), s.Hex("#E8EBF1")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#DDE1E8"), s.Hex("#CBD1DB")
		t.Border, t.Text, t.TextMuted = s.Hex("#CBD1DB"), s.Hex("#12151B"), s.Hex("#566070")
		t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#2F5FE8"), s.Hex("#2450CC"), s.Hex("#1F44B3")
	}
	t.AccentText, t.Selection, t.Focus = s.Hex("#FFFFFF"), t.Accent.Alpha(.2), t.Accent.Alpha(.8)
	t.Font, t.FontSize, t.Radius = "Inter", 12*prefs.TextScale, 6
	if t.FontSize <= 0 {
		t.FontSize = 12
	}
	if prefs.HighContrast {
		t.Scrollbar = t.Scrollbar.Alpha(1.6)
		t.Border = t.Border.Mix(t.Text, .45)
		t.TextMuted = t.TextMuted.Mix(t.Text, .4)
	}
	return t
}

// applyAppearance gives the window the chrome's light and dark themes, which
// follow the system's appearance (Settings picks it through
// mygo.Theme.SetSource) and the desktop's preferences as they change. Call
// it once, as the window's view is made.
func applyAppearance() {
	c := ui.Current()
	switch appPrefs.Appearance {
	case "dark":
		c.SetTheme(ui.DarkTheme())
	case "light":
		c.SetTheme(ui.LightTheme())
	}
	ui.Watch(c.Preferences, func(prefs, _ ui.Preferences) {
		c.SetThemes(chromeTheme(false, prefs), chromeTheme(true, prefs))
	})
}

func setAppearance(appearance string) {
	appPrefs.Appearance = appearance
	mygo.Theme.SetSource(mygo.ThemeSource(appearance))
	appPrefs.save()
}
