package editor

// browser_url.go holds the pure rules of the built-in browser: which
// addresses it opens and the viewport sizes of its device presets.

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// schemePrefix matches "scheme:" at the start of an address; a port
// ("localhost:3000") looks the same until the text after the colon is seen.
var schemePrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// isLoopbackHost reports whether host is the machine's own address, where
// a user's running app listens and plain http is acceptable.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// normalizeBrowserURL turns what the user typed into a loadable address.
// A bare host gets https, a bare loopback host (localhost:3000, 127.0.0.1,
// [::1]) gets http. Only https is accepted, plus http for loopback hosts:
// file:, javascript:, data: and the like never load.
func normalizeBrowserURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("Enter a web address.")
	}
	if !strings.Contains(raw, "://") {
		if m := schemePrefix.FindString(raw); m != "" && !isPort(raw[len(m):]) {
			return "", fmt.Errorf("%s addresses are not supported. Use http://localhost or https://.", strings.TrimSuffix(m, ":"))
		}
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//"))
	}
	if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%s addresses are not supported. Use http://localhost or https://.", u.Scheme)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//"))
	}
	loopback := isLoopbackHost(u.Hostname())
	switch {
	case u.Scheme == "":
		u.Scheme = "https"
		if loopback {
			u.Scheme = "http"
		}
	case u.Scheme == "http" && !loopback:
		return "", errors.New("Plain http is only allowed for localhost. Use https://.")
	}
	return u.String(), nil
}

// isPort reports whether rest, the text after "host:", starts with a port.
func isPort(rest string) bool {
	digits, _, _ := strings.Cut(rest, "/")
	_, err := strconv.ParseUint(digits, 10, 16)
	return err == nil
}

// browserURLAllowed reports whether a page may navigate to rawURL.
func browserURLAllowed(rawURL string) bool {
	_, err := normalizeBrowserURL(rawURL)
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

// Label is the preset's menu text, with its viewport size.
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

// browserZoomByLabel returns the zoom factor of a menu label, 1 if unknown.
func browserZoomByLabel(label string) float64 {
	for _, z := range browserZoomLevels {
		if browserZoomLabel(z) == label {
			return z
		}
	}
	return 1
}
