package session

import (
	"blueline/internal/ble"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"
)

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
	prev := googleFontsCSS
	googleFontsCSS = server.URL + "/css2"
	defer func() { googleFontsCSS = prev }()

	const family = "Blueline Test Sans"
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
	backdateFontAttempt(family, 2*fontRetryAfter)
	if ok, err := registerCachedFont(family); !ok || err != nil {
		t.Errorf("font not in the cache: %v", err)
	}
	if cssRequests.Load() != 1 || fileRequests.Load() != 1 {
		t.Errorf("%d css and %d file requests, want 1 each", cssRequests.Load(), fileRequests.Load())
	}
}

func TestUnservedFontStaysMissingAndIsNotRetried(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "no such family", http.StatusBadRequest)
	}))
	defer server.Close()
	prev := googleFontsCSS
	googleFontsCSS = server.URL
	defer func() { googleFontsCSS = prev }()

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
	backdateFontAttempt("Blueline Unserved Sans", 2*fontRetryAfter)
	s.LoadMissingFonts()
	if requests.Load() != first {
		t.Errorf("an unserved family was requested again after the retry delay: %d requests", requests.Load())
	}
}

func backdateFontAttempt(family string, age time.Duration) {
	fontsTriedMu.Lock()
	defer fontsTriedMu.Unlock()
	for key, a := range fontsTried {
		if strings.HasPrefix(key, strings.ToLower(family)+"/") {
			a.at = time.Now().Add(-age)
		}
	}
}

func TestFailedDownloadIsRetriedAfterTheDelay(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	prev := googleFontsCSS
	googleFontsCSS = server.URL
	defer func() { googleFontsCSS = prev }()

	const family = "Blueline Offline Sans"
	s := fontSession(t, family)
	s.LoadMissingFonts()
	first := requests.Load()
	s.LoadMissingFonts()
	if first == 0 || requests.Load() != first {
		t.Fatalf("%d requests after the first load and %d right after: want no retry yet", first, requests.Load())
	}
	backdateFontAttempt(family, 2*fontRetryAfter)
	s.LoadMissingFonts()
	if requests.Load() <= first {
		t.Error("the failed family was not requested again after the retry delay")
	}
}

func TestCachedFontInvalidatesTheLaidOutDesign(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	const family = "Blueline Cached Sans"
	dir, err := fontCacheDir(family)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "500.ttf"), goregular.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	s := fontSession(t, family)
	if len(s.MissingFonts()) != 1 {
		t.Fatal("expected the family to be missing before the cache is read")
	}
	if fetch, _ := s.MissingFontLoad(); fetch != nil {
		t.Error("a cached family should need no fetch")
	}
	if got := s.MissingFonts(); len(got) != 0 {
		t.Errorf("still listed as missing after registering from the cache: %v", got)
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
	prev := googleFontsCSS
	googleFontsCSS = server.URL + "/css2"
	defer func() { googleFontsCSS = prev }()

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
	prev := googleFontsCSS
	googleFontsCSS = server.URL
	defer func() { googleFontsCSS = prev }()

	doc, err := ble.Parse(strings.NewReader(`{"version":"1","imports":{"ui":"ui.lib.ble"},"children":[{"id":"one","type":"ref","ref":"ui:button"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	New(doc).LoadMissingFonts()
	if len(asked) == 0 || asked[0] != "Blueline Component Sans:wght@600" {
		t.Errorf("requested %q", asked)
	}
}
