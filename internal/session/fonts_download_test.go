package session

import (
	"fmt"
	"maquette/internal/mqt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func fontSession(t *testing.T, family string) *Session {
	t.Helper()
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[{"id":"t","type":"text","content":"x","fontFamily":"`+family+`","fontWeight":"500"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(doc)
}

func TestMissingFontIsDownloadedCachedAndRegistered(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var cssRequests, fileRequests atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/css2":
			cssRequests.Add(1)
			if got := r.URL.Query().Get("family"); got != "Maquette Test Sans:wght@500" {
				http.Error(w, "bad family "+got, http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, "@font-face {\n  font-family: 'Maquette Test Sans';\n  font-style: normal;\n  font-weight: 500;\n  src: url(%s/file.ttf) format('truetype');\n}\n", server.URL)
		case "/file.ttf":
			fileRequests.Add(1)
			w.Write(goregular.TTF)
		}
	}))
	defer server.Close()
	prev := googleFontsCSS
	googleFontsCSS = server.URL + "/css2"
	defer func() { googleFontsCSS = prev }()

	const family = "Maquette Test Sans"
	s := fontSession(t, family)
	if fontAvailable(family) {
		t.Fatal("test family already installed")
	}
	s.LoadMissingFonts()
	if !fontAvailable(family) {
		t.Fatal("family not available after the download")
	}
	if got := missingFontsIn(s.Doc.FontUses()); len(got) != 0 {
		t.Errorf("still listed as missing: %v", got)
	}

	// A later run finds it in the cache without the network.
	fontsTriedMu.Lock()
	delete(fontsTried, strings.ToLower(family))
	fontsTriedMu.Unlock()
	if !registerCachedFont(family) {
		t.Error("font not in the cache")
	}
	if cssRequests.Load() != 1 || fileRequests.Load() != 1 {
		t.Errorf("%d css and %d file requests, want 1 each", cssRequests.Load(), fileRequests.Load())
	}
}

func TestUnservedFontStaysMissingAndIsNotRetried(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "no such family", http.StatusBadRequest)
	}))
	defer server.Close()
	prev := googleFontsCSS
	googleFontsCSS = server.URL
	defer func() { googleFontsCSS = prev }()

	s := fontSession(t, "Maquette Unserved Sans")
	s.LoadMissingFonts()
	first := requests.Load()
	s.LoadMissingFonts()
	if got := missingFontsIn(s.Doc.FontUses()); len(got) != 1 {
		t.Errorf("missing fonts %v, want the family still listed", got)
	}
	if first == 0 || requests.Load() != first {
		t.Errorf("%d requests after the first load and %d after the second", first, requests.Load())
	}
}
