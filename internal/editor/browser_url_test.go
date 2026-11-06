package editor

import "testing"

func TestNormalizeBrowserURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"localhost:3000", "http://localhost:3000"},
		{"  localhost:3000/app?x=1#top ", "http://localhost:3000/app?x=1#top"},
		{"localhost", "http://localhost"},
		{"127.0.0.1:8080/path", "http://127.0.0.1:8080/path"},
		{"[::1]:5173", "http://[::1]:5173"},
		{"http://localhost:3000", "http://localhost:3000"},
		{"http://127.0.0.1", "http://127.0.0.1"},
		{"http://[::1]:3000/", "http://[::1]:3000/"},
		{"example.com", "https://example.com"},
		{"example.com:8443/docs", "https://example.com:8443/docs"},
		{"https://example.com/a", "https://example.com/a"},
		{"HTTPS://Example.com", "https://Example.com"},
	}
	for _, tt := range tests {
		got, err := normalizeBrowserURL(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("normalizeBrowserURL(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}

func TestNormalizeBrowserURLRejects(t *testing.T) {
	for _, in := range []string{
		"", "   ",
		"file:///etc/passwd", "FILE:///etc/passwd",
		"javascript:alert(1)", "JavaScript:alert(1)",
		"data:text/html,<b>x</b>", "about:blank", "blob:https://example.com/x",
		"ftp://example.com", "mailto:a@b.c",
		"http://example.com", "http://192.168.1.5:3000", "example.com:80:80",
		"https://",
	} {
		if got, err := normalizeBrowserURL(in); err == nil {
			t.Errorf("normalizeBrowserURL(%q) = %q; want an error", in, got)
		}
	}
}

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
