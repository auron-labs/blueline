package mqt

import (
	"strings"
	"testing"
)

func TestParseAcceptsOnlyTheNativeVersion(t *testing.T) {
	if _, err := Parse(strings.NewReader(`{"version":"1","children":[]}`), t.TempDir()); err != nil {
		t.Fatalf("native version: %v", err)
	}
	_, err := Parse(strings.NewReader(`{"version":"2.22","children":[]}`), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "unsupported .mqt version") {
		t.Fatalf("pen.dev version: %v", err)
	}
}
