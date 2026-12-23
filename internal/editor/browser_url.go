package editor

// browser_url.go holds the pure rules of the built-in browser: which
// addresses it opens (see pagecapture.NormalizeURL), the viewport sizes of
// its device presets and the zoom the page shows at.

import (
	"blueline/internal/pagecapture"
	"blueline/internal/textfmt"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

func browserURLAllowed(rawURL string) bool {
	_, err := pagecapture.NormalizeURL(rawURL)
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
	return fmt.Sprintf("%s · %d×%d", d.Name, d.Width, d.Height)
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

// browserZoomLevels are the zoom choices; 0 is Fit.
var browserZoomLevels = []float64{0, 0.5, 0.75, 1, 1.25, 1.5, 2}

// browserView is how the pane shows the page: its CSS viewport, and the zoom
// that scales the page and the area it shows in together, as a device
// emulator does.
type browserView struct {
	width, height, zoom float64
}

// view lays the page out in an area of w×h DIPs at zoom. A preset keeps its
// viewport; Fit shrinks it to show whole, never enlarging it. "Fit pane"
// takes the area, Fit being 100% there.
func (d browserDevice) view(zoom float64, w, h float32) browserView {
	if d.Width == 0 {
		if zoom == 0 {
			zoom = 1
		}
		return browserView{float64(w) / zoom, float64(h) / zoom, zoom}
	}
	if zoom == 0 {
		zoom = 1
		if w > 0 && h > 0 {
			zoom = min(1, float64(w)/float64(d.Width), float64(h)/float64(d.Height))
		}
	}
	return browserView{float64(d.Width), float64(d.Height), zoom}
}

// size is the page's size on screen.
func (v browserView) size() (w, h float32) {
	return float32(math.Round(v.width * v.zoom)), float32(math.Round(v.height * v.zoom))
}

func (v browserView) String() string {
	return fmt.Sprintf("%.0f × %.0f at %s", v.width, v.height, browserZoomLabel(v.zoom))
}

func browserZoomLabel(z float64) string { return textfmt.Percent(z) }

// browserPageCaption names the page shown: its host, then how long it took
// to load when that was timed.
func browserPageCaption(address string, took time.Duration) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	if took == 0 {
		return u.Host
	}
	return fmt.Sprintf("%s · loaded in %.1f s", u.Host, took.Seconds())
}

// splitAddress divides a full address into its host and what follows it,
// dropping the scheme. ok is false for an address that has no scheme.
func splitAddress(address string) (host, rest string, ok bool) {
	_, after, found := strings.Cut(address, "://")
	if !found {
		return "", "", false
	}
	if i := strings.IndexAny(after, "/?#"); i >= 0 {
		return after[:i], after[i:], i > 0
	}
	return after, "", after != ""
}

// loadTimer times the page's load, from the request to the finished page.
type loadTimer struct {
	start     time.Time
	committed bool
	// took is how long the page shown took, 0 when it was not timed.
	took time.Duration
}

func (t *loadTimer) begin(now time.Time) { t.start, t.committed = now, false }

// commit is the new page replacing the one shown.
func (t *loadTimer) commit() { t.committed, t.took = true, 0 }

// finish ends the timing, ignoring a finish that belongs to the page being
// replaced.
func (t *loadTimer) finish(now time.Time) {
	if t.committed && !t.start.IsZero() {
		t.took, t.start = now.Sub(t.start), time.Time{}
	}
}
