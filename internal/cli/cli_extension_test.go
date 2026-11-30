package cli

import (
	"strings"
	"testing"
)

func TestExtensionKeyIsStableUntilRenewed(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	first, _, code := runCLI(t, "", "extension", "key")
	again, _, _ := runCLI(t, "", "extension", "key")
	renewed, _, _ := runCLI(t, "", "extension", "key", "--new")
	if code != 0 || len(strings.TrimSpace(first)) != 64 {
		t.Fatalf("key %q, exit %d", first, code)
	}
	if again != first || renewed == first {
		t.Fatalf("key %q then %q, renewed %q", first, again, renewed)
	}
}
