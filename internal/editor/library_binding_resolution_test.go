package editor

import (
	"path/filepath"
	"penpoc/internal/pen"
	"penpoc/internal/session"
	"strings"
	"testing"
)

// A mode chosen in the mockup must reach the design system through the
// vendored library's contract variable: mockup -> library `primary` ->
// `$acme:brand` -> the design system's per-mode value.
func TestModeResolvesThroughBoundLibraryContract(t *testing.T) {
	dir := t.TempDir()
	writeLibraryJSON(t, filepath.Join(dir, "acme.lib.pen"), `{
		"version":"2.22","themes":{"mode":["Light","Dark"]},
		"penpoc":{"schemaVersion":1,"designSystem":{"title":"Acme"}},
		"variables":{"brand":{"type":"color","value":[{"value":"#2563EB","theme":{"mode":"Light"}},{"value":"#93C5FD","theme":{"mode":"Dark"}}]}}
	}`)
	writeLibraryJSON(t, filepath.Join(dir, "libraries", "kit", "kit.lib.pen"), `{
		"version":"2.22","imports":{"acme":"../../acme.lib.pen"},
		"penpoc":{"schemaVersion":1,"designSystem":{"title":"Kit"},"componentLibrary":{"id":"kit","name":"Kit","revision":1,"contract":[{"name":"primary","type":"color"}]}},
		"variables":{"primary":{"type":"color","value":"$acme:brand"}},
		"children":[{"id":"button","type":"frame","reusable":true,"width":80,"height":40,"fill":"$primary"}]
	}`)
	for name, themes := range map[string]string{"declared": `"themes":{"mode":["Light","Dark"]},`, "undeclared": ``} {
		t.Run(name, func(t *testing.T) {
			d, err := pen.Parse(strings.NewReader(`{"version":"2.22",`+themes+`"imports":{"kit":"libraries/kit/kit.lib.pen"},
				"children":[{"id":"b","type":"ref","ref":"kit:button"}]}`), dir)
			if err != nil {
				t.Fatal(err)
			}
			for mode, want := range map[string]string{"Light": "#2563EB", "Dark": "#93C5FD"} {
				d.ThemeOverride = pen.Theme{"mode": mode}
				s := session.New(d)
				e := s.FindPath("b")
				if got, ok := d.EvalStr(e.Node, "fill", s.Doc.ThemeAt(e)); !ok || got != want {
					t.Fatalf("%s: fill = %q (%v), want %q", mode, got, ok, want)
				}
			}
		})
	}
}
