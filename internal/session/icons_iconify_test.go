package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const testIconifySVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M10 20v-6h4v6h5v-8h3L12 3L2 12h3v8z"/></svg>`

func iconifySession(t *testing.T, name string, copies int) *Session {
	t.Helper()
	names := make([]string, copies)
	for i := range names {
		names[i] = name
	}
	return iconifySessionNames(t, names)
}

func iconifySessionNames(t *testing.T, names []string) *Session {
	t.Helper()
	var nodes strings.Builder
	for i, name := range names {
		if i > 0 {
			nodes.WriteByte(',')
		}
		fmt.Fprintf(&nodes, `{"id":"icon-%d","type":"icon","x":%d,"y":0,"width":24,"height":24,"library":"mdi","icon":%q}`, i, i*30, strings.TrimPrefix(name, "mdi:"))
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":240,"height":40,"children":[`+nodes.String()+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(doc)
}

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
	prev := icons.IconifyAPI
	icons.IconifyAPI = server.URL
	t.Cleanup(func() { icons.IconifyAPI = prev })
}

func prepareIconifyTest(t *testing.T) {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", t.TempDir())
}

func TestIconifyIsDownloadedOnceAndReportedReady(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusOK, testIconifySVG, &requests)
	const name = "mdi:home"
	s := iconifySession(t, name, 2)
	s.LoadMissingIconifyIcons()
	if _, problem := icons.Lookup("mdi", strings.TrimPrefix(name, "mdi:")); problem != "" {
		t.Fatalf("icon did not load: %s", problem)
	}
	if requests.Load() != 1 {
		t.Errorf("%d requests for two uses, want one", requests.Load())
	}
	for _, finding := range s.CheckFindings() {
		if finding.Kind == ble.FindingUnknownIcon {
			t.Errorf("unexpected finding %+v", finding)
		}
	}
}

func TestMissingIconifyIconIsNotRetriedInOneRun(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusNotFound, "", &requests)
	const name = "mdi:missing-test"
	s := iconifySession(t, name, 1)
	s.LoadMissingIconifyIcons()
	s.LoadMissingIconifyIcons()
	if requests.Load() != 1 {
		t.Errorf("%d requests, want no retry of a 404", requests.Load())
	}
	if got := icons.IconifyStatusOf(name); got.State != icons.IconifyMissing {
		t.Errorf("status = %+v", got)
	}
	var problem string
	for _, finding := range s.CheckFindings() {
		if finding.Kind == ble.FindingUnknownIcon {
			problem = finding.Problem
		}
	}
	if !strings.Contains(problem, "no Iconify icon") || !strings.Contains(problem, "similar: home, house") {
		t.Errorf("problem = %q", problem)
	}
}

func TestIconifyReferencesInsideInstancesAreScanned(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusOK, testIconifySVG, &requests)
	dir := t.TempDir()
	library := `{"version":"1","children":[{"id":"badge","type":"frame","reusable":true,"width":40,"height":40,"children":[{"id":"inner","type":"icon","width":24,"height":24,"library":"mdi","icon":"inside"}]}]}`
	design := `{"version":"1","imports":{"ui":"library.lib.ble"},"children":[{"id":"instance","type":"ref","ref":"ui:badge","x":0,"y":0}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.lib.ble"), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "design.ble"), []byte(design), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "design.ble"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	s.LoadMissingIconifyIcons()
	if requests.Load() != 1 {
		t.Errorf("%d requests for icon inside instance, want 1", requests.Load())
	}
	if _, problem := icons.Lookup("mdi", "inside"); problem != "" {
		t.Errorf("icon inside instance did not load: %s", problem)
	}
}

func TestScriptGeneratedIconifyIconsAreScanned(t *testing.T) {
	prepareIconifyTest(t)
	var requests atomic.Int32
	useIconifyServer(t, http.StatusOK, testIconifySVG, &requests)
	dir := t.TempDir()
	script := `import { defineScript } from "blueline";
export default defineScript({
  generate() {
    return { children: [{ type: "icon", width: 24, height: 24, library: "mdi", icon: "generated" }] };
  },
});`
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "main.ts"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"gen","type":"script","width":100,"height":40,"scriptUri":"./scripts/main.ts"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	s.LoadMissingIconifyIcons()
	if requests.Load() != 1 {
		t.Errorf("%d requests for a script-generated icon, want 1", requests.Load())
	}
	if _, problem := icons.Lookup("mdi", "generated"); problem != "" {
		t.Errorf("script-generated icon did not load: %s", problem)
	}
}
