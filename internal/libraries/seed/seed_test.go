package seed

import (
	"bytes"
	"encoding/json"
	"flag"
	"image/color"
	"image/png"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite starter-ui.lib.mqt from Build")

func built(t *testing.T) []byte {
	t.Helper()
	doc, err := Build()
	if err != nil {
		t.Fatal(err)
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The committed document is Build's output. Regenerate it with
// go test ./internal/libraries/seed -run TestEmbeddedStarterIsCurrent -update.
func TestEmbeddedStarterIsCurrent(t *testing.T) {
	want := built(t)
	if *update {
		if err := os.WriteFile(FileName, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return // the embedded copy is the old one until the next build
	}
	if !bytes.Equal(Starter(), want) {
		t.Fatalf("%s is stale: run go test ./internal/libraries/seed -run TestEmbeddedStarterIsCurrent -update", FileName)
	}
	if !bytes.Equal(built(t), want) {
		t.Fatal("Build is not deterministic")
	}
}

func parse(t *testing.T) *mqt.Document {
	t.Helper()
	d, err := mqt.Parse(strings.NewReader(string(Starter())), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStarterIsASealedLibraryAtRevisionOne(t *testing.T) {
	d := parse(t)
	meta := d.ComponentLibrary()
	if meta == nil || meta.ID != StarterID || meta.Name != Name || meta.Revision != 1 || meta.ContentHash == "" || meta.Source != nil {
		t.Fatalf("metadata = %+v", meta)
	}
	if hash, _ := d.ComponentLibraryHash(); hash != meta.ContentHash {
		t.Fatalf("content hash %s does not match the document (%s)", meta.ContentHash, hash)
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Components take every colour, the corner radius and the font from the
// contract. Only a pill radius, the checkbox's small corner and shadows are
// literal.
func TestComponentsUseOnlyContractTokens(t *testing.T) {
	d := parse(t)
	contract := map[string]string{}
	for _, tok := range d.ComponentLibrary().Contract {
		contract[tok.Name] = tok.Type
	}
	if len(contract) != len(starterContract) || len(d.Components()) == 0 {
		t.Fatalf("contract %d tokens, %d components", len(contract), len(d.Components()))
	}
	for _, name := range []string{"background", "foreground", "card", "card-foreground", "primary", "primary-foreground", "secondary", "secondary-foreground", "muted", "muted-foreground", "accent", "accent-foreground", "destructive", "destructive-foreground", "border", "input", "ring", "radius", "font-sans"} {
		if contract[name] == "" {
			t.Errorf("contract lacks %s", name)
		}
	}
	for _, root := range d.Components() {
		var walk func(n *mqt.Node)
		walk = func(n *mqt.Node) {
			for key, v := range n.Props {
				switch key {
				case "fill", "stroke", "fontFamily":
					checkToken(t, root.ID, n.ID, key, v, contract)
				case "cornerRadius":
					if s, ok := v.(string); ok {
						checkToken(t, root.ID, n.ID, key, s, contract)
					} else if f := toFloat(v); f != 4 && f != float64(pill) {
						t.Errorf("%s/%s: literal cornerRadius %v", root.ID, n.ID, v)
					}
				}
			}
			for _, c := range n.Children {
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
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), Starter(), 0o600); err != nil {
		t.Fatal(err)
	}
	library := parse(t)
	var refs []string
	for _, c := range library.Components() {
		refs = append(refs, `{"id":"i-`+c.ID+`","type":"ref","ref":"kit:`+c.ID+`"}`)
	}
	mockup := `{"version":"1","themes":{"mode":["Light","Dark"]},"imports":{"kit":"` + FileName + `"},"children":[
		{"id":"page","type":"frame","layout":"vertical","gap":16,"padding":24,"width":900,"fill":"$kit:background","children":[` + strings.Join(refs, ",") + `]}]}`
	var sheets []string
	for _, mode := range []string{"Light", "Dark"} {
		d, err := mqt.Parse(strings.NewReader(mockup), dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		d.ThemeOverride = mqt.Theme{"mode": mode}
		s := session.New(d)
		for _, c := range library.Components() {
			e := s.FindPath("page/i-" + c.ID)
			if e == nil {
				t.Errorf("%s in %s: instance did not resolve", c.ID, mode)
			} else if box := s.Layout().Boxes[e]; box.W <= 0 || box.H <= 0 {
				t.Errorf("%s in %s: box %+v", c.ID, mode, box)
			}
		}
		out := filepath.Join(dir, mode+".png")
		if err := s.ExportImage(out, 1); err != nil {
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
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return color.RGBAModel.Convert(img.At(2, 2)).(color.RGBA)
}
