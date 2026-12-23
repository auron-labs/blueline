package looks

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each look's sample screen, in testdata, is built only from the look's
// components and text styles.
func TestLooksAreCompleteAndPassTheDesignCheck(t *testing.T) {
	if len(All()) < 1 {
		t.Fatal("no looks bundled")
	}
	for _, look := range All() {
		t.Run(look.Name, func(t *testing.T) {
			doc := look.Document()
			system := doc.DesignSystem()
			if strings.TrimSpace(system.Overview) == "" || look.Summary == "" {
				t.Fatal("no overview")
			}
			look.Thumbnail()
			if len(system.TextStyles) == 0 || len(system.Components) < 6 {
				t.Fatalf("%d text styles and %d components", len(system.TextStyles), len(system.Components))
			}
			for name := range system.TextStyles {
				f, ok := doc.EvalStr(ble.NewNode("t", "text", map[string]any{"fontFamily": "$type." + name + ".family"}), "fontFamily", nil)
				if !ok {
					t.Fatalf("text style %s has no family", name)
				}
				if ble.IsReflexFont(f) {
					t.Errorf("text style %s is set in %s, a default face", name, f)
				}
			}

			path := filepath.Join("testdata", look.Name+".ble")
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			sample, err := ble.Parse(f, "testdata")
			if err != nil {
				t.Fatal(err)
			}
			for _, finding := range session.New(sample).CheckFindings() {
				// Icons are fetched from Iconify, which a test does not reach.
				if finding.Kind == "unknown-icon" {
					continue
				}
				t.Errorf("%s: %s %s", finding.NodeID, finding.Kind, finding.Problem)
			}
		})
	}
}
