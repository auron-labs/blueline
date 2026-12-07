package editor

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/session"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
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

func TestUnknownIconDrawsAPlaceholderAndIsReported(t *testing.T) {
	for _, tc := range []struct{ props, problem string }{
		{`"library":"Material Symbols Sharp","icon":"home"`, `"Material Symbols Sharp" is not an Iconify icon set`},
		{`"library":"mdi","icon":"Home"`, `"Home" is not an Iconify icon name`},
		{`"library":"lucide"`, "no icon name"},
		{`"icon":"editor-not-loaded"`, `"lucide:editor-not-loaded" has not been loaded`},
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

func TestIconPickerSearchesAndSetsTheIcon(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	var searched string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searched = r.URL.Query().Get("prefix") + ":" + r.URL.Query().Get("query")
			fmt.Fprint(w, `{"icons":["lucide:shopping-cart","lucide:shopping-bag","mdi:shopping"]}`)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`)
	}))
	t.Cleanup(server.Close)
	prev := session.IconifyAPI
	session.IconifyAPI = server.URL
	t.Cleanup(func() { session.IconifyAPI = prev })

	a, cleanup, err := newHarnessFillEditor("../../fixtures", harnessIconsDocument, func(s *canvas) { s.Sel = []string{harnessIconsNode} })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	main := make(chan func(), 4)
	a.cv.runOnMain = func(f func()) { main <- f }
	a.iconQuery = "shopping"
	a.cv.showLayers = false // a layer row shows the same name as the picker's result
	if tt := ui.NewTester(a.view, 1440, 900); !tt.HasText("Searching…") {
		t.Fatalf("no search in progress in %v", tt.Texts())
	}
	// The search result, then the arrival of its artwork.
	for range 2 {
		select {
		case f := <-main:
			f()
		case <-time.After(2 * time.Second):
			t.Fatal("the search did not finish")
		}
	}
	if searched != "lucide:shopping" {
		t.Errorf("searched %q", searched)
	}
	if got := icons.IconifyStatusOf("lucide:shopping-cart"); got.State != icons.IconifyReady {
		t.Errorf("result artwork status = %+v", got)
	}

	if got := strings.Join(a.iconSearch.names, ","); got != "shopping-cart,shopping-bag" {
		t.Errorf("results = %s, want only the node's icon set", got)
	}
	tt := ui.NewTester(a.view, 1440, 900)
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
