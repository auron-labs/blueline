package fonts

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"
)

func useGoogleFonts(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	prev := GoogleFontsCSS
	GoogleFontsCSS = server.URL + "/css2"
	t.Cleanup(func() { GoogleFontsCSS = prev })
	return server
}

func fetchFaces(family string, faces ...Face) error {
	step, err := Fetch(family, faces)
	if err != nil || step == nil {
		return err
	}
	return step()
}

func backdateAttempts(family string, age time.Duration) {
	attemptsMu.Lock()
	defer attemptsMu.Unlock()
	for key, a := range attempts {
		if strings.HasPrefix(key, strings.ToLower(family)+"/") {
			a.at = time.Now().Add(-age)
			attempts[key] = a
		}
	}
}

func TestFetchedFaceIsCachedAndRegistered(t *testing.T) {
	var server *httptest.Server
	server = useGoogleFonts(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/css2" {
			_, _ = w.Write(goregular.TTF)
			return
		}
		fmt.Fprintf(w, "@font-face {\n  font-family: 'X';\n  font-style: italic;\n  font-weight: 500;\n  src: url(%s/file.ttf) format('truetype');\n}\n", server.URL)
	})
	const family = "Blueline Fetched Sans"
	if err := fetchFaces(family, Face{Weight: 500, Italic: true}); err != nil {
		t.Fatal(err)
	}
	if step, _ := Fetch(family, []Face{{Weight: 500, Italic: true}}); step != nil {
		t.Error("a cached face is fetched again")
	}
	if ok, err := RegisterCached(family); !ok || err != nil {
		t.Fatalf("RegisterCached = %v, %v", ok, err)
	}
	if !Available(family) || !Downloaded(family) {
		t.Error("the fetched family is not available")
	}
	if ok, _ := RegisterCached(family); ok {
		t.Error("a registered face was registered again")
	}
}

func TestUnservedFamilyIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	useGoogleFonts(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "no such family", http.StatusBadRequest)
	})
	const family = "Blueline Unserved Sans"
	if err := fetchFaces(family, Face{Weight: 400}); err == nil || !strings.Contains(err.Error(), family) {
		t.Errorf("err = %v, want it to name the family", err)
	}
	first := requests.Load()
	backdateAttempts(family, 2*retryAfter)
	if err := fetchFaces(family, Face{Weight: 400}); err != nil || requests.Load() != first {
		t.Errorf("an unserved family was requested again: %d requests, err %v", requests.Load(), err)
	}
}

func TestFailedFetchIsRetriedAfterTheDelay(t *testing.T) {
	var requests atomic.Int32
	useGoogleFonts(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	const family = "Blueline Offline Sans"
	_ = fetchFaces(family, Face{Weight: 400})
	first := requests.Load()
	if step, _ := Fetch(family, []Face{{Weight: 400}}); first == 0 || step != nil {
		t.Fatalf("%d requests; a failed face is tried again at once: %v", first, step != nil)
	}
	backdateAttempts(family, 2*retryAfter)
	_ = fetchFaces(family, Face{Weight: 400})
	if requests.Load() <= first {
		t.Error("the failed family was not requested again after the retry delay")
	}
}

func TestCachedFaceMakesTheFamilyAvailable(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	const family = "Blueline Cached Sans"
	dir, err := cacheDir(family)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "500.ttf"), goregular.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, missing := Missing(family); !missing {
		t.Fatal("expected the family to be missing before the cache is read")
	}
	if step, err := Fetch(family, []Face{{Weight: 500}}); step != nil || err != nil {
		t.Errorf("a cached face needs no fetch: %v", err)
	}
	if ok, err := RegisterCached(family); !ok || err != nil {
		t.Fatalf("RegisterCached = %v, %v", ok, err)
	}
	if _, missing := Missing(family); missing {
		t.Error("still missing after registering from the cache")
	}
}

func TestParseFontFacesReadsEachFace(t *testing.T) {
	got := parseFontFaces(`/* latin */
@font-face { font-family: 'X'; font-style: normal; font-weight: 400; src: url(https://h/400.ttf) format('truetype'); }
@font-face { font-family: 'X'; font-style: italic; font-weight: 700; src: url( "https://h/700i.ttf" ); }
@media screen { .a { src: url(https://h/ignored.ttf) } }`)
	want := map[Face]string{{Weight: 400}: "https://h/400.ttf", {Weight: 700, Italic: true}: "https://h/700i.ttf"}
	if len(got) != len(want) {
		t.Fatalf("parseFontFaces = %v", got)
	}
	for face, src := range want {
		if got[face] != src {
			t.Errorf("%+v: %q, want %q", face, got[face], src)
		}
	}
}
