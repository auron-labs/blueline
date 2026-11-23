package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"image"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func renderIcon(t *testing.T, props string) (*image.RGBA, *session.Session) {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":48,"height":48,"fill":"#FFFFFF","children":[{"id":"icon","type":"icon","x":0,"y":0,"width":48,"height":48,"fill":"#000000",`+props+`}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	return exportedPixels(t, s, 1), s
}

func inkPixels(img *image.RGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 128 {
			n++
		}
	}
	return n
}

func TestIconsOutsideTheOldSubsetDraw(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range []string{"camera", "shopping-cart", "battery-charging", "credit-card"} {
		img, _ := renderIcon(t, `"library":"lucide","icon":"`+name+`"`)
		if ink := inkPixels(img); ink < 40 {
			t.Errorf("%s drew only %d dark pixels", name, ink)
		}
		key := string(img.Pix)
		if seen[key] {
			t.Errorf("%s drew the same pixels as another icon", name)
		}
		seen[key] = true
	}
}

func TestIconNamesAreForgiving(t *testing.T) {
	want, _ := renderIcon(t, `"icon":"house"`)
	for _, name := range []string{"home", "Home", "HOUSE "} {
		got, _ := renderIcon(t, `"icon":"`+name+`"`)
		if string(got.Pix) != string(want.Pix) {
			t.Errorf("%q does not draw the house icon", name)
		}
	}
	feather, _ := renderIcon(t, `"library":"feather","icon":"house"`)
	if string(feather.Pix) != string(want.Pix) {
		t.Error("the feather library does not draw from Lucide")
	}
}

func TestUnknownIconDrawsAPlaceholderAndIsReported(t *testing.T) {
	for _, tc := range []struct{ props, problem string }{
		{`"icon":"no-such-icon"`, `no Lucide icon named "no-such-icon"`},
		{`"library":"phosphor","icon":"no-such-icon"`, `no Phosphor icon named "no-such-icon"`},
		{`"library":"Material Symbols Sharp","icon":"no_such_icon"`, `no Material Sharp icon named "no_such_icon"`},
		{`"library":"fontawesome","icon":"star"`, `no "fontawesome" icon library`},
		{`"library":"lucide"`, "no icon name"},
	} {
		img, s := renderIcon(t, tc.props)
		if ink := inkPixels(img); ink == 0 {
			t.Errorf("%s: placeholder is blank", tc.props)
		}
		var found []ble.BindingFinding
		for _, f := range s.CheckFindings() {
			if f.Kind == ble.FindingUnknownIcon {
				found = append(found, f)
			}
		}
		if len(found) != 1 || found[0].NodeID != "icon" || !strings.Contains(found[0].Problem, tc.problem) {
			t.Errorf("%s: findings %+v", tc.props, found)
		}
	}
}

func TestKnownIconsAreNotReported(t *testing.T) {
	_, s := renderIcon(t, `"library":"lucide","icon":"camera"`)
	for _, f := range s.CheckFindings() {
		t.Errorf("unexpected finding %+v", f)
	}
}

func TestCheckDesignReportsUnknownIconWithSimilarNames(t *testing.T) {
	_, s := renderIcon(t, `"icon":"arrow-rite"`)
	data, err := json.Marshal(s.CheckFindings())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "unknown-icon") {
		t.Fatalf("findings: %s", data)
	}
	if found := s.CheckFindings(); len(found) != 1 || !strings.Contains(found[0].Problem, "similar: arrow-") {
		t.Errorf("no suggestions in %+v", found)
	}
}

func TestIconPickerSearchesAndSetsTheIcon(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a, cleanup, err := newHarnessFillEditor("../../fixtures", harnessIconsDocument, func(s *canvas) { s.Sel = []string{harnessIconsNode} })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	a.iconQuery = "shopping"
	a.cv.showLayers = false // a layer row shows the same name as the picker's result
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Search icons") {
		t.Fatalf("no search box in %v", tt.Texts())
	}
	undo := a.cv.WS.UndoDepth()
	if err := tt.Click("shopping-cart"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.Find(harnessIconsNode).Value("icon"); got != "shopping-cart" {
		t.Errorf("icon = %v", got)
	}
	if got := a.cv.WS.UndoDepth() - undo; got != 1 {
		t.Errorf("choosing added %d undo steps", got)
	}
}

func TestEveryLibraryDrawsItsIcons(t *testing.T) {
	seen := map[string]string{}
	for _, tc := range []struct{ library, icon string }{
		{"lucide", "star"},
		{"Material Symbols Outlined", "star"},
		{"Material Symbols Rounded", "favorite"},
		{"Material Symbols Sharp", "settings"},
		{"phosphor", "star"},
		{"Material Symbols Outlined", "check_circle"},
		{"phosphor", "arrow-left"},
	} {
		props := `"library":"` + tc.library + `","icon":"` + tc.icon + `"`
		img, s := renderIcon(t, props)
		if ink := inkPixels(img); ink < 40 {
			t.Errorf("%s drew only %d dark pixels", props, ink)
		}
		if findings := s.CheckFindings(); len(findings) != 0 {
			t.Errorf("%s reported %+v", props, findings)
		}
		if other, dup := seen[string(img.Pix)]; dup {
			t.Errorf("%s drew the same pixels as %s", props, other)
		}
		seen[string(img.Pix)] = props
	}
}

func TestMaterialNamesAcceptEitherSeparator(t *testing.T) {
	want, _ := renderIcon(t, `"library":"Material Symbols Outlined","icon":"arrow_back"`)
	got, _ := renderIcon(t, `"library":"Material Symbols Outlined","icon":"arrow-back"`)
	if string(got.Pix) != string(want.Pix) {
		t.Error("arrow-back does not draw arrow_back")
	}
}

func TestPhosphorWeightChangesTheRendering(t *testing.T) {
	ink := map[int]int{}
	pixels := map[string]int{}
	for _, weight := range []int{100, 300, 400, 700} {
		img, _ := renderIcon(t, `"library":"phosphor","icon":"heart","weight":`+strconv.Itoa(weight))
		ink[weight] = inkPixels(img)
		pixels[string(img.Pix)]++
	}
	if len(pixels) != 4 {
		t.Errorf("weights drew %d distinct images, want 4 (ink %v)", len(pixels), ink)
	}
	if ink[100] >= ink[300] || ink[300] >= ink[400] || ink[400] >= ink[700] {
		t.Errorf("ink does not grow with weight: %v", ink)
	}
	unset, _ := renderIcon(t, `"library":"phosphor","icon":"heart"`)
	regular, _ := renderIcon(t, `"library":"phosphor","icon":"heart","weight":400`)
	if string(unset.Pix) != string(regular.Pix) {
		t.Error("an unset weight does not draw regular")
	}
}

// Icons the Lucide set lacks (a reported run saw them drawn as a scan glyph
// and not flagged) must draw the placeholder and be reported, whichever way
// the library is written.
func TestMissingLucideIconsDrawThePlaceholderAndAreReported(t *testing.T) {
	scan, _ := renderIcon(t, `"icon":"scan"`)
	placeholder, _ := renderIcon(t, `"icon":"no-such-icon"`)
	for _, name := range []string{"history", "align-justify"} {
		for _, props := range []string{
			`"icon":"` + name + `"`,
			`"library":"lucide","icon":"` + name + `"`,
			`"library":"Lucide","icon":"` + strings.ToUpper(name) + `"`,
			`"library":"lucide","icon":"` + name + `","name":"` + name + `"`,
		} {
			img, s := renderIcon(t, props)
			if string(img.Pix) == string(scan.Pix) {
				t.Errorf("%s drew the scan glyph", props)
			}
			if string(img.Pix) != string(placeholder.Pix) {
				t.Errorf("%s did not draw the placeholder", props)
			}
			var found []ble.BindingFinding
			for _, f := range s.CheckFindings() {
				if f.Kind == ble.FindingUnknownIcon {
					found = append(found, f)
				}
			}
			if len(found) != 1 || !strings.Contains(found[0].Problem, "similar: ") {
				t.Errorf("%s: findings %+v", props, found)
			}
		}
	}
}
