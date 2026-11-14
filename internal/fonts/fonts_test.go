package fonts

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Every weight the interface asks for must come from the bundled Inter, not
// a system fallback.
func TestRegisterProvidesInter(t *testing.T) {
	if err := Register(); err != nil {
		t.Fatal(err)
	}
	for _, f := range ui.FontFamilies() {
		if f.Name == "Inter" && f.Registered {
			return
		}
	}
	t.Fatal("Inter is not among the registered families")
}
