package session

import "testing"

func TestCSSColor(t *testing.T) {
	if got := cssColor("rgba(10,20,30,0.5)"); got != "#0A141E7F" {
		t.Fatalf("cssColor rgba: %s", got)
	}
	if got := cssColor("transparent"); got != "" {
		t.Fatalf("cssColor transparent: %q", got)
	}
}
