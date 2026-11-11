package editor

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/theme"
)

type chromePalette struct {
	bg, panel, raised, border, text, muted, accent, subtle, success, canvas, selected ui.Color
}

func appPalette(c *ui.Context) chromePalette {
	t := c.Theme()
	p := chromePalette{
		bg: t.Background, panel: ui.Hex("#FFFFFF"), raised: t.Surface, border: t.Border,
		text: t.Text, muted: t.TextMuted, accent: t.Accent, canvas: ui.Hex("#E6E7EB"), selected: t.Selection,
		subtle: ui.Hex("#E4EBFF"), success: ui.Hex("#14944F"),
	}
	if t.Dark {
		p.panel, p.subtle, p.success = ui.Hex("#16191F"), ui.Hex("#1B2747"), ui.Hex("#3DD68C")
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
		t.Background, t.Surface = ui.Hex("#0F1115"), ui.Hex("#262B35")
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#2F3541"), ui.Hex("#363C49")
		t.Border, t.Text, t.TextMuted = ui.Hex("#363C49"), ui.Hex("#F2F4F8"), ui.Hex("#9AA3B2")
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
