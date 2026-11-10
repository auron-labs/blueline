package editor

import "testing"

func TestBrowserURLAllowedMatchesNormalization(t *testing.T) {
	if !browserURLAllowed("http://localhost:3000/next") || !browserURLAllowed("https://example.com") {
		t.Error("loopback http and https must be allowed")
	}
	if browserURLAllowed("file:///tmp/x.html") || browserURLAllowed("http://example.com") {
		t.Error("file and non-loopback http must be refused")
	}
}

func TestBrowserDeviceViewport(t *testing.T) {
	fit := browserDeviceByLabel("anything else")
	if _, _, ok := fit.viewport(1); !ok {
		t.Error("an unknown preset must fill the pane")
	}
	phone := browserDeviceByLabel(browserDevices[1].Label())
	if w, h, fit := phone.viewport(1); fit || w != 393 || h != 852 {
		t.Errorf("iPhone at 100%% = %vx%v fit=%v; want 393x852", w, h, fit)
	}
	// Zoom scales the area with the page, so the CSS viewport stays the preset's.
	desktop := browserDeviceByLabel("Desktop (1440×900)")
	if w, h, _ := desktop.viewport(0.5); w != 720 || h != 450 {
		t.Errorf("Desktop at 50%% = %vx%v; want 720x450", w, h)
	}
	if w, _, _ := browserDeviceByLabel("iPad (820×1180)").viewport(1.25); w != 1025 {
		t.Errorf("iPad at 125%% width = %v; want 1025", w)
	}
}

func TestBrowserZoomLabels(t *testing.T) {
	for _, z := range browserZoomLevels {
		if got := browserZoomByLabel(browserZoomLabel(z)); got != z {
			t.Errorf("zoom %v round-trips to %v", z, got)
		}
	}
	if browserZoomByLabel("bogus") != 1 {
		t.Error("an unknown zoom label must mean 100%")
	}
}
