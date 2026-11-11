package editor

// browser_url.go holds the pure rules of the built-in browser: which
// addresses it opens (see tools.NormalizeBrowserURL) and the viewport sizes of
// its device presets.

import (
	"fmt"
	"maquette/internal/tools"
	"math"
)

func browserURLAllowed(rawURL string) bool {
	_, err := tools.NormalizeBrowserURL(rawURL)
	return err == nil
}

// browserDevice is a viewport preset; a zero size fills the browser pane.
type browserDevice struct {
	Name          string
	Width, Height int
}

var browserDevices = []browserDevice{
	{Name: "Fit pane"},
	{Name: "iPhone 15", Width: 393, Height: 852},
	{Name: "iPad", Width: 820, Height: 1180},
	{Name: "Desktop", Width: 1440, Height: 900},
}

func (d browserDevice) Label() string {
	if d.Width == 0 {
		return d.Name
	}
	return fmt.Sprintf("%s (%d×%d)", d.Name, d.Width, d.Height)
}

// browserDeviceByLabel finds a preset by its menu text, defaulting to the
// pane-filling one.
func browserDeviceByLabel(label string) browserDevice {
	for _, d := range browserDevices {
		if d.Label() == label {
			return d
		}
	}
	return browserDevices[0]
}

// viewport returns the on-screen size of the page area at zoom. The page
// keeps the preset's CSS viewport: zooming scales the page and the area
// together, as a device emulator does. fit is true when the pane decides.
func (d browserDevice) viewport(zoom float64) (w, h float32, fit bool) {
	if d.Width == 0 {
		return 0, 0, true
	}
	return float32(math.Round(float64(d.Width) * zoom)), float32(math.Round(float64(d.Height) * zoom)), false
}

var browserZoomLevels = []float64{0.5, 0.75, 1, 1.25, 1.5, 2}

func browserZoomLabel(z float64) string { return fmt.Sprintf("%.0f%%", z*100) }

func browserZoomByLabel(label string) float64 {
	for _, z := range browserZoomLevels {
		if browserZoomLabel(z) == label {
			return z
		}
	}
	return 1
}
