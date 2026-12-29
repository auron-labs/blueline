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
	"blueline/internal/icons"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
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
		if b, ok := boxes.Get(e); ok {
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

func renderFixture(d *ble.Document) *image.RGBA { return renderFixtureIn("system", d) }

// renderFixtureIn is renderFixture in the appearance named.
func renderFixtureIn(appearance string, d *ble.Document) *image.RGBA {
	sess := newCanvas(d)
	sess.sh.prefs.Appearance = appearance
	app := &editorApp{cv: sess}
	tt := testerIn(sess.sh.prefs, func() { app.view() }, 1280, 860)
	// The design check runs once a frame passes without the layout changing.
	tt.Frame()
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
//
// Linux distributions' text libraries also round a few glyph edge pixels
// differently: up to outlierPixels may differ by up to outlierTolerance.
const (
	renderTolerance  = 2
	outlierTolerance = 8
	outlierPixels    = 50
)

// firstRenderDifference describes the pixel of got that takes it past what
// may differ from want, or returns "" when they match.
func firstRenderDifference(got, want image.Image) string {
	if got.Bounds().Size() != want.Bounds().Size() {
		return fmt.Sprintf("size %v, want %v", got.Bounds().Size(), want.Bounds().Size())
	}
	g, w := got.Bounds().Min, want.Bounds().Min
	size := got.Bounds().Size()
	outliers := 0
	for y := range size.Y {
		for x := range size.X {
			r1, g1, b1, a1 := got.At(g.X+x, g.Y+y).RGBA()
			r2, g2, b2, a2 := want.At(w.X+x, w.Y+y).RGBA()
			worst := 0
			for _, c := range [][2]uint32{{r1, r2}, {g1, g2}, {b1, b2}, {a1, a2}} {
				worst = max(worst, abs(int(c[0]>>8)-int(c[1]>>8)))
			}
			if worst <= renderTolerance {
				continue
			}
			outliers++
			if worst > outlierTolerance || outliers > outlierPixels {
				return fmt.Sprintf("pixel (%d,%d) is %v, want %v", x, y, got.At(g.X+x, g.Y+y), want.At(w.X+x, w.Y+y))
			}
		}
	}
	return ""
}

// lucideCheckSVG is Iconify's lucide:check, which components.ble draws.
const lucideCheckSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M20 6L9 17l-5-5"/></svg>`

func TestCompareFixtures(t *testing.T) {
	if err := icons.StoreIconifySVG("lucide:check", []byte(lucideCheckSVG)); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"nested-frame.ble", "components.ble", "layout-flex.ble",
		"text-typography.ble", "appearance.ble", "themes.ble",
		"imports.ble", "exports.ble", "browser-node.ble",
		"script-node.ble", "shadows.ble", "noise.ble",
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
			slices.Sort(g.Errors)
			got, _ := json.MarshalIndent(g, "", "  ")
			path := goldenPath(name)
			if update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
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
			if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
				t.Fatalf("%s mismatch against golden\ngot:  %s\nwant: %s", name, got, want)
			}
			// The reference renders come from Linux's renderer and the bundled
			// fonts; macOS and Windows draw text with their own engines (Core Text,
			// DirectWrite), so only the structural golden applies there.
			if runtime.GOOS != "linux" {
				return
			}
			file, err := os.Open(renderedPath(name))
			if err != nil {
				t.Fatalf("no reference render for %s (run UPDATE_GOLDEN=1): %v", name, err)
			}
			defer func() { _ = file.Close() }()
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

// TestCompareMultilingualRenderSmoke keeps the mixed-script and emoji fixture
// in the real render path without comparing its pixels: those glyphs
// intentionally come from the host's fallback fonts, which no Linux runner
// image guarantees.
func TestCompareMultilingualRenderSmoke(t *testing.T) {
	d := parseFixture(t, "text-multilingual.ble")
	if err := d.Validate(); err != nil {
		t.Fatalf("validate text-multilingual.ble: %v", err)
	}
	img := renderFixtureIn("light", d)
	if got, want := img.Bounds().Size(), image.Pt(1280, 860); got != want {
		t.Fatalf("render size %v, want %v", got, want)
	}
	// The document is fitted in the canvas's centre. Count visible ink there,
	// away from the tool strip and zoom control; missing-font tofu boxes count
	// as ink too, since this test only requires the fallback text path to draw.
	ink := 0
	for y := 240; y < 660; y++ {
		for x := 420; x < 850; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			dr, dg, db := int(r>>8)-229, int(g>>8)-231, int(b>>8)-235
			if max(abs(dr), abs(dg), abs(db)) > 30 {
				ink++
			}
		}
	}
	if ink < 100 {
		t.Fatalf("multilingual render has %d ink pixels in the canvas centre; fallback text did not draw", ink)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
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
			defer func() { _ = f.Close() }()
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
