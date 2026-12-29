package seed

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"bytes"
	"encoding/json"
	"flag"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the starter documents from build")

func built(t *testing.T, s Starter) []byte {
	t.Helper()
	doc, err := build(s)
	if err != nil {
		t.Fatal(err)
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The committed documents are build's output. Regenerate them with
// go test ./internal/libraries/seed -run TestEmbeddedStartersAreCurrent -update.
func TestEmbeddedStartersAreCurrent(t *testing.T) {
	for _, s := range Starters {
		want := built(t, s)
		if *update {
			if err := os.WriteFile(s.FileName, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue // the embedded copy is the old one until the next build
		}
		if !bytes.Equal(s.Document(), want) {
			t.Fatalf("%s is stale: run go test ./internal/libraries/seed -run TestEmbeddedStartersAreCurrent -update", s.FileName)
		}
		if !bytes.Equal(built(t, s), want) {
			t.Fatalf("%s: Build is not deterministic", s.Key)
		}
	}
}

func parse(t *testing.T, s Starter) *ble.Document {
	t.Helper()
	d, err := ble.Parse(strings.NewReader(string(s.Document())), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStartersHaveDistinctIdentities(t *testing.T) {
	keys, ids, files := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range Starters {
		if keys[s.Key] || ids[s.ID] || files[s.FileName] {
			t.Fatalf("starter %s repeats a key, id or file name", s.Key)
		}
		keys[s.Key], ids[s.ID], files[s.FileName] = true, true, true
		if got, ok := Lookup(s.Key); !ok || got.ID != s.ID {
			t.Fatalf("Lookup(%q) = %+v, %v", s.Key, got, ok)
		}
	}
	if _, ok := Lookup("missing"); ok {
		t.Fatal("Lookup found a starter that does not exist")
	}
}

func TestStartersAreSealedLibrariesAtRevisionOne(t *testing.T) {
	for _, s := range Starters {
		d := parse(t, s)
		meta := d.ComponentLibrary()
		if meta == nil || meta.ID != s.ID || meta.Name != s.Name || meta.Revision != 1 || meta.ContentHash == "" || meta.Source != nil {
			t.Fatalf("%s: metadata = %+v", s.Key, meta)
		}
		if hash, _ := d.ComponentLibraryHash(); hash != meta.ContentHash {
			t.Fatalf("%s: content hash %s does not match the document (%s)", s.Key, meta.ContentHash, hash)
		}
		if err := d.Validate(); err != nil {
			t.Fatalf("%s: %v", s.Key, err)
		}
	}
}

// Components take every colour, the corner radius and the font from the
// contract. Only a pill radius, the small corners of nested controls and
// shadows are literal.
func TestComponentsUseOnlyContractTokens(t *testing.T) {
	cases := []struct {
		starter  Starter
		required []string
		corners  []float64 // literal corner radii the starter allows
	}{
		{Shadcn, []string{"background", "foreground", "card", "card-foreground", "primary", "primary-foreground", "secondary", "secondary-foreground", "muted", "muted-foreground", "accent", "accent-foreground", "destructive", "destructive-foreground", "border", "input", "ring", "radius", "font-sans"}, []float64{4, pill}},
		{UIArc, []string{"background", "surface", "surface-raised", "surface-muted", "foreground", "text-secondary", "text-muted", "border", "border-strong", "control-on", "control-glyph", "control-track", "control-thumb", "control-thumb-on", "success", "warning", "danger", "info", "radius-control", "radius-panel", "radius-surface", "font-body"}, []float64{5, 6, 10, pill}},
	}
	for _, tc := range cases {
		t.Run(tc.starter.Key, func(t *testing.T) { componentsUseOnlyContractTokens(t, tc.starter, tc.required, tc.corners) })
	}
}

func componentsUseOnlyContractTokens(t *testing.T, starter Starter, required []string, corners []float64) {
	d := parse(t, starter)
	contract := map[string]string{}
	for _, tok := range d.ComponentLibrary().Contract {
		contract[tok.Name] = tok.Type
	}
	if len(contract) != len(generators[starter.Key].tokens) || len(d.Components()) == 0 {
		t.Fatalf("contract %d tokens, %d components", len(contract), len(d.Components()))
	}
	for _, name := range required {
		if contract[name] == "" {
			t.Errorf("contract lacks %s", name)
		}
	}
	for _, root := range d.Components() {
		var walk func(n *ble.Node)
		walk = func(n *ble.Node) {
			for key, v := range n.Props() {
				switch key {
				case "fill", "stroke", "fontFamily":
					checkToken(t, root.ID, n.ID, key, v, contract)
				case "cornerRadius":
					if s, ok := v.(string); ok {
						checkToken(t, root.ID, n.ID, key, s, contract)
					} else if f := toFloat(v); !slices.Contains(corners, f) {
						t.Errorf("%s/%s: literal cornerRadius %v", root.ID, n.ID, v)
					}
				}
			}
			for _, c := range n.Children() {
				walk(c)
			}
		}
		walk(root)
	}
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return -1
}

func checkToken(t *testing.T, component, node, key string, v any, contract map[string]string) {
	t.Helper()
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, "$") || contract[strings.TrimPrefix(s, "$")] == "" {
		t.Errorf("%s/%s: %s = %v is not a contract token", component, node, key, v)
	}
}

// Every component, placed in a mockup that imports the library, lays out to a
// real size and draws in both modes.
func TestEveryComponentRendersInBothModes(t *testing.T) {
	for _, s := range Starters {
		t.Run(s.Key, func(t *testing.T) { everyComponentRendersInBothModes(t, s) })
	}
}

func everyComponentRendersInBothModes(t *testing.T, s Starter) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, s.FileName), s.Document(), 0o600); err != nil {
		t.Fatal(err)
	}
	library := parse(t, s)
	refs := make([]string, 0, len(library.Components()))
	for _, c := range library.Components() {
		refs = append(refs, `{"id":"i-`+c.ID+`","type":"ref","ref":"kit:`+c.ID+`"}`)
	}
	mockup := `{"version":"1","themes":{"mode":["Light","Dark"]},"imports":{"kit":"` + s.FileName + `"},"children":[
		{"id":"page","type":"frame","layout":"vertical","gap":16,"padding":24,"width":900,"fill":"$kit:background","children":[` + strings.Join(refs, ",") + `]}]}`
	sheets := make([]string, 0, 2)
	for _, mode := range []string{"Light", "Dark"} {
		d, err := ble.Parse(strings.NewReader(mockup), dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		d.ThemeOverride = ble.Theme{"mode": mode}
		s := session.New(d)
		for _, c := range library.Components() {
			e := s.FindPath("page/i-" + c.ID)
			if e == nil {
				t.Errorf("%s in %s: instance did not resolve", c.ID, mode)
			} else if box := s.Layout().Boxes.At(e); box.W <= 0 || box.H <= 0 {
				t.Errorf("%s in %s: box %+v", c.ID, mode, box)
			}
		}
		out := filepath.Join(dir, mode+".png")
		if _, err := s.ExportFile(out, 1); err != nil {
			t.Fatal(err)
		}
		sheets = append(sheets, out)
	}
	light, dark := pixel(t, sheets[0]), pixel(t, sheets[1])
	if light == dark {
		t.Fatalf("page background is %v in both modes", light)
	}
}

func pixel(t *testing.T, path string) color.RGBA {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return color.RGBAModel.Convert(img.At(2, 2)).(color.RGBA)
}
