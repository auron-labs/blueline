package editor

import (
	"strings"
	"testing"
)

// The pane's web view needs a native window, so its select state and page
// controls are exercised live; what a person typing an address and opening
// the pane see without one is covered here.
func TestBrowserAddressFieldRejectsUnsupportedAddresses(t *testing.T) {
	for _, tc := range []struct{ typed, notice string }{
		{"", "Enter a web address."},
		{"file:///etc/passwd", "file addresses are not supported"},
		{"http://example.com", "Plain http is only allowed for localhost and local network addresses"},
	} {
		a := &editorApp{}
		a.browser.addr = tc.typed
		// A nil web view would panic if a load were attempted.
		a.loadBrowserAddress()
		b := a.browser
		if !strings.Contains(b.notice, tc.notice) || b.pending != "" || b.addr != tc.typed {
			t.Errorf("%q: notice %q, pending %q, addr %q", tc.typed, b.notice, b.pending, b.addr)
		}
	}
}

func TestOpeningTheBrowserWithoutAWindowReportsWhy(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	if err := tt.Click("Open browser"); err != nil {
		t.Fatal(err)
	}
	if a.browser.open {
		t.Error("the pane opened without a web view")
	}
	if !tt.HasText("Could not open the browser: the editor window is not ready") {
		t.Errorf("no explanation in %v", tt.Texts())
	}
}
