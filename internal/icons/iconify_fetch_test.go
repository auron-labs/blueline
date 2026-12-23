package icons

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testIconifySVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M10 20v-6h4v6h5v-8h3L12 3L2 12h3v8z"/></svg>`

func useIconifyServer(t *testing.T, status int, body string, requests *atomic.Int32) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			fmt.Fprint(w, `{"icons":["mdi:home","mdi:house"]}`)
			return
		}
		requests.Add(1)
		if status != http.StatusOK {
			http.Error(w, "icon error", status)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	prev := IconifyAPI
	IconifyAPI = server.URL
	t.Cleanup(func() { IconifyAPI = prev })
}

func prepareIconifyTest(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	resetIconifyEntries()
}

func loadIconify(names ...string) error {
	fetch, _ := LoadIconify(names)
	if fetch == nil {
		return nil
	}
	return fetch()
}

func writeIconifyCache(t *testing.T, name, data string) string {
	t.Helper()
	path, err := iconifyCachePath(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIconifyIsDownloadedCachedAndReady(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusOK, testIconifySVG, &requests)
	if err := loadIconify("mdi:home"); err != nil {
		t.Fatal(err)
	}
	if _, problem := Lookup("mdi", "home"); problem != "" {
		t.Fatalf("icon did not load: %s", problem)
	}
	path, err := iconifyCachePath("mdi:home")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testIconifySVG {
		t.Errorf("cache read %d bytes, err %v", len(data), err)
	}
	if err := loadIconify("mdi:home"); err != nil || requests.Load() != 1 {
		t.Errorf("%d requests, err %v; a ready icon is not fetched again", requests.Load(), err)
	}
}

func TestCachedIconifyNeedsNoRequest(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusInternalServerError, "", &requests)
	writeIconifyCache(t, "mdi:cached", testIconifySVG)
	fetch, cached := LoadIconify([]string{"mdi:cached"})
	if fetch != nil || !cached {
		t.Fatalf("cached icon: fetch %v, cached %v", fetch != nil, cached)
	}
	if _, problem := Lookup("mdi", "cached"); problem != "" {
		t.Errorf("cached icon did not load: %s", problem)
	}
}

func TestCorruptIconifyCacheIsRefetched(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusOK, testIconifySVG, &requests)
	path := writeIconifyCache(t, "mdi:corrupt", "not svg")
	if err := loadIconify("mdi:corrupt"); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Errorf("%d requests, want the corrupt cache refetched once", requests.Load())
	}
	if data, _ := os.ReadFile(path); string(data) != testIconifySVG {
		t.Error("corrupt cache was not replaced")
	}
}

func TestMissingIconifyIconIsNotRetriedInOneRun(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusNotFound, "", &requests)
	const name = "mdi:missing-test"
	if err := loadIconify(name); err != nil {
		t.Errorf("a missing icon is an answer, not a failure: %v", err)
	}
	if err := loadIconify(name); err != nil {
		t.Error(err)
	}
	if requests.Load() != 1 {
		t.Errorf("%d requests, want no retry of a 404", requests.Load())
	}
	got := IconifyStatusOf(name)
	if got.State != IconifyMissing || got.Problem != "similar: home, house" {
		t.Errorf("status = %+v", got)
	}
}

func TestFailedIconifyLoadIsRetriedOnlyAfterBackoff(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusServiceUnavailable, "", &requests)
	const name = "mdi:offline-test"
	if err := loadIconify(name); err == nil || !strings.Contains(err.Error(), name) {
		t.Errorf("failure = %v, want it to name the icon", err)
	}
	if err := loadIconify(name); err != nil || requests.Load() != 1 {
		t.Fatalf("%d requests, err %v; a transient failure is not retried at once", requests.Load(), err)
	}
	iconifyCache.Lock()
	entry := iconifyCache.entries[name]
	entry.at = time.Now().Add(-2 * iconifyRetryAfter)
	iconifyCache.entries[name] = entry
	iconifyCache.Unlock()
	_ = loadIconify(name)
	if requests.Load() != 2 {
		t.Errorf("%d requests after backoff, want 2", requests.Load())
	}
	if got := IconifyStatusOf(name); got.State != IconifyFailed {
		t.Errorf("status = %+v", got)
	}
}

func TestIconifyFetchesInOneLoadRunTogether(t *testing.T) {
	prepareIconifyTest(t)
	var requests, active atomic.Int32
	// Each request waits until two are in flight at once, which happens only
	// when they run together.
	together := make(chan struct{})
	var meet sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if active.Add(1) >= 2 {
			meet.Do(func() { close(together) })
		}
		select {
		case <-together:
		case <-time.After(5 * time.Second):
		}
		active.Add(-1)
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, testIconifySVG)
	}))
	t.Cleanup(server.Close)
	prev := IconifyAPI
	IconifyAPI = server.URL
	t.Cleanup(func() { IconifyAPI = prev })

	names := []string{"mdi:parallel-one", "mdi:parallel-two", "mdi:parallel-three", "mdi:parallel-four"}
	if err := loadIconify(names...); err != nil {
		t.Fatal(err)
	}
	if int(requests.Load()) != len(names) {
		t.Errorf("%d requests, want %d", requests.Load(), len(names))
	}
	select {
	case <-together:
	default:
		t.Error("the requests ran one at a time")
	}
}
