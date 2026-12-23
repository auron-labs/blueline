package session

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func useGoogleFonts(t *testing.T, endpoint string) {
	t.Helper()
	prev := fonts.GoogleFontsCSS
	fonts.GoogleFontsCSS = endpoint
	t.Cleanup(func() { fonts.GoogleFontsCSS = prev })
}

func fontSession(t *testing.T, family string) *Session {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"t","type":"text","content":"x","fontFamily":"`+family+`","fontWeight":"500"}]}`), t.TempDir())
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
			if got := r.URL.Query().Get("family"); got != "Blueline Test Sans:wght@500" {
				http.Error(w, "bad family "+got, http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, "@font-face {\n  font-family: 'Blueline Test Sans';\n  font-style: normal;\n  font-weight: 500;\n  src: url(%s/file.ttf) format('truetype');\n}\n", server.URL)
		case "/file.ttf":
			fileRequests.Add(1)
			_, _ = w.Write(goregular.TTF)
		}
	}))
	defer server.Close()
	useGoogleFonts(t, server.URL+"/css2")

	const family = "Blueline Test Sans"
	s := fontSession(t, family)
	if fonts.Available(family) {
		t.Fatal("test family already installed")
	}
	s.LoadMissingFonts()
	if !fonts.Available(family) {
		t.Fatal("family not available after the download")
	}
	if got := missingFontsIn(s.Doc.FontUses()); len(got) != 0 {
		t.Errorf("still listed as missing: %v", got)
	}
	if cssRequests.Load() != 1 || fileRequests.Load() != 1 {
		t.Errorf("%d css and %d file requests, want 1 each", cssRequests.Load(), fileRequests.Load())
	}
}

func TestUnservedFontStaysMissingAndIsReported(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "no such family", http.StatusBadRequest)
	}))
	defer server.Close()
	useGoogleFonts(t, server.URL)

	s := fontSession(t, "Blueline Unserved Sans")
	s.LoadMissingFonts()
	first := requests.Load()
	s.LoadMissingFonts()
	if got := missingFontsIn(s.Doc.FontUses()); len(got) != 1 {
		t.Errorf("missing fonts %v, want the family still listed", got)
	}
	if !strings.Contains(s.Status, "Blueline Unserved Sans") {
		t.Errorf("status %q does not report the unserved font", s.Status)
	}
	if first == 0 || requests.Load() != first {
		t.Errorf("%d requests after the first load and %d after the second", first, requests.Load())
	}
}

// A family cached by an earlier design still gets the weights a later one uses,
// including weights applied after the design was opened.
func TestNewWeightOfACachedFontIsDownloaded(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var asked []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/css2" {
			_, _ = w.Write(goregular.TTF)
			return
		}
		_, spec, _ := strings.Cut(r.URL.Query().Get("family"), "@")
		weight, _ := strconv.Atoi(spec)
		asked = append(asked, spec)
		fmt.Fprintf(w, "@font-face {\n  font-weight: %d;\n  src: url(%s/file.ttf);\n}\n", weight, server.URL)
	}))
	defer server.Close()
	useGoogleFonts(t, server.URL+"/css2")

	s := fontSession(t, "Blueline Weighted Sans")
	s.LoadMissingFonts()
	if err := s.WS.EditSimple("Bold", func(d *ble.Document) { d.Children[0].Set("fontWeight", "700") }); err != nil {
		t.Fatal(err)
	}
	s.LoadMissingFonts()
	s.LoadMissingFonts()
	if got := strings.Join(asked, " "); got != "500 700" {
		t.Errorf("weights requested: %q, want \"500 700\"", got)
	}
}

func TestLibraryFontsLoadWithTheDesignsThatUseIt(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "libraries", "brand")
	file := filepath.Join(lib, "fonts", "brand.ttf")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, goregular.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "brand.lib.ble"), []byte(`{"version":"1","children":[],"blueline":{"schemaVersion":1,"fonts":["fonts/brand.ttf"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","imports":{"brand":"libraries/brand/brand.lib.ble"},"children":[]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := New(doc); s.fontFiles[file] != "Go" {
		t.Errorf("library font not loaded: %v, status %q", s.fontFiles, s.Status)
	}
}

// Text that exists only through a component is detected and its weight fetched.
func TestFontOfAComponentInstanceIsDownloaded(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ui.lib.ble"), []byte(`{"version":"1","children":[{"id":"button","type":"frame","reusable":true,"children":[{"id":"label","type":"text","content":"Go","fontFamily":"Blueline Component Sans","fontWeight":"600"}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("family"))
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	useGoogleFonts(t, server.URL)

	doc, err := ble.Parse(strings.NewReader(`{"version":"1","imports":{"ui":"ui.lib.ble"},"children":[{"id":"one","type":"ref","ref":"ui:button"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	New(doc).LoadMissingFonts()
	if len(asked) == 0 || asked[0] != "Blueline Component Sans:wght@600" {
		t.Errorf("requested %q", asked)
	}
}
