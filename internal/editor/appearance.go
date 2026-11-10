package editor

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/theme"
)

type chromePalette struct {
	bg, panel, raised, border, text, muted, accent, canvas, selected ui.Color
}

func appPalette(c *ui.Context) chromePalette {
	t := c.Theme()
	p := chromePalette{
		bg: t.Background, panel: ui.Hex("#FFFFFF"), raised: t.Surface, border: t.Border,
		text: t.Text, muted: t.TextMuted, accent: t.Accent, canvas: ui.Hex("#E6E7EB"), selected: t.Selection,
	}
	if t.Dark {
		p.panel = ui.Hex("#141416")
	}
	return p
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
		t.Background, t.Surface = ui.Hex("#0E0E10"), ui.Hex("#1D1D21")
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#2A2A2F"), ui.Hex("#3A3A41")
		t.Border, t.Text, t.TextMuted = ui.Hex("#26262B"), ui.Hex("#F2F2F4"), ui.Hex("#A4A4AD")
	} else {
		t.Background, t.Surface = ui.Hex("#F5F5F7"), ui.Hex("#F0F0F3")
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#E6E7EB"), ui.Hex("#DADBDF")
		t.Border, t.Text, t.TextMuted = ui.Hex("#DADBDF"), ui.Hex("#202024"), ui.Hex("#656570")
	}
	t.Accent, t.AccentHover, t.AccentPressed = ui.Hex("#087CFA"), ui.Hex("#208BFF"), ui.Hex("#096AD7")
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
