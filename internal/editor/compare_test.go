package editor

// compare_test.go is the reference-comparison harness. For every
// fixture it records the expanded tree's boxes and key effective
// properties into a golden file, renders the document through the real
// view/painter into an RGBA image compared with its reference PNG in
// fixtures/rendered/, and checks malformed files fail with the recorded class
// of error.
//
// Run:        go test -run 'TestCompare' ./...
// Regenerate: UPDATE_GOLDEN=1 go test -run 'TestCompare' ./...
//
// Any deliberate behavior change updates no golden silently: a real
// mismatch fails the test, and the render that failed is written to the
// temporary directory for review.

import (
	"blueline/internal/ble"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
)

type goldenFile struct {
	Schema   string       `json:"schema"`
	Fixture  string       `json:"fixture"`
	Nodes    int          `json:"nodes"`
	Expanded []goldenNode `json:"expanded"`
	Errors   []string     `json:"errors,omitempty"`
}

type goldenNode struct {
	Path    string  `json:"path"`
	Type    string  `json:"type"`
	Ref     string  `json:"ref,omitempty"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Fill    string  `json:"fill,omitempty"`
	Content string  `json:"content,omitempty"`
}

func collect(d *ble.Document) []goldenNode {
	laid := d.Layout(ble.EstimateMeasurer{})
	boxes, roots := laid.Boxes, laid.Roots
	var out []goldenNode
	var walk func(e *ble.Expanded, prefix string)
	walk = func(e *ble.Expanded, prefix string) {
		path := prefix + e.Node.ID
		gn := goldenNode{Path: path, Type: e.Node.Type}
		if e.Ref != nil {
			gn.Ref = e.Ref.RefID()
		}
		if b, ok := boxes[e]; ok {
			gn.X, gn.Y, gn.W, gn.H = round2(b.X), round2(b.Y), round2(b.W), round2(b.H)
		}
		t := d.ThemeAt(e)
		if v, ok := d.EvalStr(e.Node, "fill", t); ok {
			gn.Fill = v
		}
		if v, ok := d.EvalStr(e.Node, "content", t); ok {
			gn.Content = v
		}
		out = append(out, gn)
		for _, k := range e.Children {
			walk(k, path+"/")
		}
	}
	for _, r := range roots {
		walk(r, "")
	}
	return out
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

func goldenPath(name string) string {
	return filepath.Join("../../fixtures", "golden", name+".json")
}

func renderedPath(name string) string {
	return filepath.Join("../../fixtures", "rendered", name+".png")
}

func renderFixture(d *ble.Document) *image.RGBA {
	sess := newCanvas(d)
	app := &editorApp{cv: sess}
	tt := ui.NewTester(func(c *ui.Context) { app.view(c) }, 1280, 860)
	tt.Frame()
	return tt.Image()
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode render: %v", err)
	}
	return buf.Bytes()
}

// renderTolerance is the largest difference per colour channel that still
// matches. The renderer's atlases outlive each test, so what was painted
// earlier in the process can round a few pixels differently.
const renderTolerance = 2

// firstRenderDifference describes the first pixel of got that differs from
// want beyond renderTolerance, or returns "" when they match.
func firstRenderDifference(got, want image.Image) string {
	if got.Bounds().Size() != want.Bounds().Size() {
		return fmt.Sprintf("size %v, want %v", got.Bounds().Size(), want.Bounds().Size())
	}
	g, w := got.Bounds().Min, want.Bounds().Min
	size := got.Bounds().Size()
	for y := range size.Y {
		for x := range size.X {
			r1, g1, b1, a1 := got.At(g.X+x, g.Y+y).RGBA()
			r2, g2, b2, a2 := want.At(w.X+x, w.Y+y).RGBA()
			for _, c := range [][2]uint32{{r1, r2}, {g1, g2}, {b1, b2}, {a1, a2}} {
				if d := int(c[0]>>8) - int(c[1]>>8); d > renderTolerance || -d > renderTolerance {
					return fmt.Sprintf("pixel (%d,%d) is %v, want %v", x, y, got.At(g.X+x, g.Y+y), want.At(w.X+x, w.Y+y))
				}
			}
		}
	}
	return ""
}

func TestCompareFixtures(t *testing.T) {
	names := []string{
		"nested-frame.ble", "components.ble", "layout-flex.ble",
		"text-typography.ble", "appearance.ble", "themes.ble",
		"imports.ble", "exports.ble", "browser-node.ble",
		"script-node.ble",
		"romlin.lib.ble", "romlin.ble",
	}
	update := os.Getenv("UPDATE_GOLDEN") == "1"
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			d := parseFixture(t, name)
			if err := d.Validate(); err != nil {
				t.Fatalf("validate %s: %v", name, err)
			}
			img := renderFixture(d)
			g := goldenFile{
				Schema: "blueline-compare-1", Fixture: name,
				Nodes:    d.NodeCount(),
				Expanded: collect(d),
			}
			for alias, err := range d.LibErrors() {
				g.Errors = append(g.Errors, fmt.Sprintf("%s: %v", alias, err))
			}
			sort.Strings(g.Errors)
			got, _ := json.MarshalIndent(g, "", "  ")
			path := goldenPath(name)
			if update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(renderedPath(name), encodePNG(t, img), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("no golden for %s (run UPDATE_GOLDEN=1): %v", name, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%s mismatch against golden\ngot:  %s\nwant: %s", name, got, want)
			}
			// The reference renders come from the Linux font stack; macOS and
			// Windows draw text with their own engines (Core Text, DirectWrite),
			// so only the structural golden applies there.
			if runtime.GOOS != "linux" {
				return
			}
			file, err := os.Open(renderedPath(name))
			if err != nil {
				t.Fatalf("no reference render for %s (run UPDATE_GOLDEN=1): %v", name, err)
			}
			defer file.Close()
			reference, err := png.Decode(file)
			if err != nil {
				t.Fatal(err)
			}
			if diff := firstRenderDifference(img, reference); diff != "" {
				failed := filepath.Join(os.TempDir(), "blueline-render-"+name+".png")
				_ = os.WriteFile(failed, encodePNG(t, img), 0o644)
				t.Fatalf("%s render differs: %s; this render is at %s", name, diff, failed)
			}
		})
	}
}

// TestCompareMalformed verifies each malformed fixture fails with its
// recorded class of error.
func TestCompareMalformed(t *testing.T) {
	expect := map[string]string{
		"broken.ble":      "not a .ble document",
		"bad-version.ble": "unsupported .ble version",
		"dup-ids.ble":     "duplicate id",
		"missing-ref.ble": "targets missing node",
		"cycle.ble":       "cycle",
	}
	for name, want := range expect {
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(filepath.Join("../../fixtures", "malformed", name))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			d, err := ble.Parse(f, "../../fixtures/malformed")
			if err == nil {
				err = d.Validate()
			}
			if err == nil {
				t.Fatalf("%s: want error containing %q", name, want)
			}
			if !containsFold(err.Error(), want) {
				t.Fatalf("%s: error %q lacks %q", name, err, want)
			}
		})
	}
}

func containsFold(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := range len(sub) {
			c1, c2 := s[i+j], sub[j]
			if c1 >= 'A' && c1 <= 'Z' {
				c1 += 32
			}
			if c2 >= 'A' && c2 <= 'Z' {
				c2 += 32
			}
			if c1 != c2 {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// TestDashboardView renders the dashboard headlessly against the fixture
// recents and checks the window shows cards, previews and controls.
func TestDashboardView(t *testing.T) {
	tmp := t.TempDir()
	// Point the recents store at a temp HOME so the test owns it.
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	for _, name := range []string{"nested-frame.ble", "components.ble", "missing-file.ble"} {
		p := filepath.Join(tmp, name)
		if name != "missing-file.ble" {
			src, err := os.ReadFile(filepath.Join("../../fixtures", name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, src, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		addRecent(p)
	}
	d := &dashboard{grid: true, documents: true, thumbs: map[string]*docThumb{}}
	img := ui.Render(func(c *ui.Context) { d.view(c) }, 980, 680, 1)
	// The dashboard must draw previews: the frame must not be a flat
	// background. Sample ink coverage.
	var ink, total int
	bg := img.RGBAAt(8, 8)
	for y := 0; y < img.Bounds().Dy(); y += 4 {
		for x := 0; x < img.Bounds().Dx(); x += 4 {
			px := img.RGBAAt(x, y)
			if px.R != bg.R || px.G != bg.G || px.B != bg.B {
				ink++
			}
			total++
		}
	}
	if ink*100/total < 3 {
		t.Fatalf("dashboard looks empty (ink %d/%d)", ink, total)
	}
	if n := len(d.cards()); n != 3 {
		t.Fatalf("cards: got %d, want 3 (incl. missing file)", n)
	}
	// Removing a recent must preserve its file.
	target := filepath.Join(tmp, "components.ble")
	removeRecent(target)
	for _, e := range loadRecents() {
		if e.Path == target {
			t.Fatal("removeRecent did not drop the entry")
		}
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("removeRecent removed the file: %v", err)
	}
}
