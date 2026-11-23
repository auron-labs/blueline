package editor

import "testing"

func TestBrowserURLAllowedMatchesNormalization(t *testing.T) {
	if !browserURLAllowed("http://localhost:3000/next") || !browserURLAllowed("http://192.168.1.20:5173") || !browserURLAllowed("https://example.com") {
		t.Error("local-network http and https must be allowed")
	}
	if browserURLAllowed("file:///tmp/x.html") || browserURLAllowed("http://example.com") {
		t.Error("file and public http must be refused")
	}
}

func TestBrowserDeviceView(t *testing.T) {
	pane := browserDeviceByLabel("anything else")
	if got := pane.view(0, 1000, 600); got != (browserView{1000, 600, 1}) {
		t.Errorf("an unknown preset must fill the pane at 100%%, got %+v", got)
	}
	// Zooming a pane-filling page shrinks its CSS viewport, as a browser's zoom does.
	if got := pane.view(1.25, 1000, 600); got != (browserView{800, 480, 1.25}) {
		t.Errorf("pane at 125%% = %+v; want an 800×480 viewport", got)
	}
	phone := browserDeviceByLabel(browserDevices[1].Label())
	if w, h := phone.view(1, 1000, 600).size(); w != 393 || h != 852 {
		t.Errorf("iPhone at 100%% = %v×%v; want 393×852", w, h)
	}
	// Zoom scales the area with the page, so the CSS viewport stays the preset's.
	desktop := browserDeviceByLabel("Desktop · 1440×900")
	if v := desktop.view(0.5, 1000, 600); v.width != 1440 || v.height != 900 {
		t.Errorf("Desktop at 50%% has a %v×%v viewport; want 1440×900", v.width, v.height)
	} else if w, h := v.size(); w != 720 || h != 450 {
		t.Errorf("Desktop at 50%% = %v×%v; want 720×450", w, h)
	}
	if w, _ := browserDeviceByLabel("iPad · 820×1180").view(1.25, 1000, 600).size(); w != 1025 {
		t.Errorf("iPad at 125%% width = %v; want 1025", w)
	}
}

func TestBrowserFitShowsThePresetWhole(t *testing.T) {
	desktop := browserDeviceByLabel("Desktop · 1440×900")
	v := desktop.view(0, 1032, 640)
	if w, h := v.size(); w > 1032 || h > 640 || (w != 1032 && h != 640) {
		t.Errorf("Fit = %v×%v; want the largest size inside 1032×640", w, h)
	}
	if got := v.String(); got != "1440×900 at 71%" {
		t.Errorf("caption %q", got)
	}
	if got := desktop.view(0, 2000, 1200).zoom; got != 1 {
		t.Errorf("Fit enlarged the page to %v", got)
	}
}

func TestBrowserPageCaption(t *testing.T) {
	for _, tc := range []struct{ url, title, want string }{
		{"https://example.com/pricing", "Pricing", "example.com · Pricing"},
		{"http://localhost:3000/", "", "localhost:3000"},
		{"about:blank", "", ""},
	} {
		if got := browserPageCaption(tc.url, tc.title); got != tc.want {
			t.Errorf("%q, %q: %q; want %q", tc.url, tc.title, got, tc.want)
		}
	}
}
