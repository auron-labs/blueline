package editor

import (
	"encoding/json"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// renderIcon draws one 48×48 icon node on white and returns its pixels.
func renderIcon(t *testing.T, props string) (*image.RGBA, *session) {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":48,"height":48,"fill":"#FFFFFF","children":[{"id":"icon","type":"icon","x":0,"y":0,"width":48,"height":48,"fill":"#000000",`+props+`}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s.renderRegion(pen.Rect{W: 48, H: 48}, 1), s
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

func TestEveryAliasPointsAtAnIcon(t *testing.T) {
	for alias, target := range lucideAliases {
		if _, ok := lucideAccessors[target]; !ok {
			t.Errorf("alias %q points at missing icon %q", alias, target)
		}
		if _, ok := lucideAccessors[alias]; ok {
			t.Errorf("alias %q shadows a real icon", alias)
		}
	}
}

func TestUnknownIconDrawsAPlaceholderAndIsReported(t *testing.T) {
	for _, tc := range []struct{ props, problem string }{
		{`"icon":"no-such-icon"`, `no Lucide icon named "no-such-icon"`},
		{`"library":"phosphor","icon":"star"`, "not bundled"},
		{`"library":"lucide"`, "no icon name"},
	} {
		img, s := renderIcon(t, tc.props)
		if ink := inkPixels(img); ink == 0 {
			t.Errorf("%s: placeholder is blank", tc.props)
		}
		var found []pen.BindingFinding
		for _, f := range s.checkFindings() {
			if f.Kind == pen.FindingUnknownIcon {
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
	for _, f := range s.checkFindings() {
		t.Errorf("unexpected finding %+v", f)
	}
}

func TestCheckDesignReportsUnknownIconWithSimilarNames(t *testing.T) {
	_, s := renderIcon(t, `"icon":"arrow-rite"`)
	data, err := json.Marshal(s.checkFindings())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "unknown-icon") {
		t.Fatalf("findings: %s", data)
	}
	if found := s.checkFindings(); len(found) != 1 || !strings.Contains(found[0].Problem, "similar: arrow-") {
		t.Errorf("no suggestions in %+v", found)
	}
}

func TestSearchIconsRanksAndCaps(t *testing.T) {
	if got := searchIcons("", 10); got != nil {
		t.Errorf("empty query = %v", got)
	}
	results := searchIcons("arrow-right", 5)
	if len(results) != 5 || results[0] != "arrow-right" {
		t.Errorf("arrow-right = %v", results)
	}
	if all := searchIcons("arrow", 1000); len(all) < 30 || !strings.HasPrefix(all[0], "arrow") {
		t.Errorf("arrow gave %d results starting %v", len(all), all[:3])
	}
	if got := searchIcons("camera", 10); !slices.Contains(got, "camera") || got[0] != "camera" {
		t.Errorf("camera = %v", got)
	}
	// Words match in any order and a renamed icon is found by its old name.
	if got := searchIcons("right arrow", 200); !slices.Contains(got, "arrow-right") {
		t.Errorf("word order: %v", got)
	}
	if got := searchIcons("home", 3); got[0] != "house" {
		t.Errorf("home = %v", got)
	}
	if got := searchIcons("zzzzzz", 10); len(got) != 0 {
		t.Errorf("zzzzzz = %v", got)
	}
}

func TestIconPickerSearchesAndSetsTheIcon(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a, cleanup, err := newHarnessFillEditor("../../fixtures", harnessIconsDocument, func(s *session) { s.sel = []string{harnessIconsNode} })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	a.iconQuery = "shopping"
	a.sess.showLayers = false // a layer row shows the same name as the picker's result
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Search icons") {
		t.Fatalf("no search box in %v", tt.Texts())
	}
	undo := a.sess.ws.UndoDepth()
	if err := tt.Click("shopping-cart"); err != nil {
		t.Fatal(err)
	}
	if got := a.sess.doc.Find(harnessIconsNode).Props["icon"]; got != "shopping-cart" {
		t.Errorf("icon = %v", got)
	}
	if got := a.sess.ws.UndoDepth() - undo; got != 1 {
		t.Errorf("choosing added %d undo steps", got)
	}
}
