package toolhost

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/session"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appsettings "github.com/auron-labs/mygo/framework/settings"
	"github.com/auron-labs/mygo/framework/settings/jsonfile"
)

const slotDoc = `{"version":"1","children":[{"type":"frame","id":"page","width":400,"height":300,"children":[
{"type":"rectangle","id":"hero","width":400,"height":200,"fill":"#D9D4C7","blueline":{"picture":"A loaf on a floured board"}}]}]}`

// pictureServer serves an Openverse-shaped search whose results, by query,
// point back at files on the same server.
func pictureServer(t *testing.T) *httptest.Server {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 6))); err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/":
			files := map[string][]string{"loaf": {"/loaf.png"}, "page": {"/page"}, "huge": {"/huge.png"}, "gone": {"/missing.png", "/loaf.png"}}[r.URL.Query().Get("q")]
			results := make([]map[string]string, 0, len(files))
			for _, f := range files {
				results = append(results, map[string]string{"title": "Loaf", "url": srv.URL + f, "creator": "A. Baker", "license": "by", "license_version": "2.0", "license_url": "https://creativecommons.org/licenses/by/2.0/", "foreign_landing_url": srv.URL + "/about" + f})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/loaf.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(buf.Bytes())
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, "<html></html>")
		case "/huge.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bytes.Repeat([]byte{0}, 2048))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func findImageHost(t *testing.T, search string, design ...string) (*Host, *session.Session, string) {
	t.Helper()
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	before := openverseURL
	openverseURL = search
	t.Cleanup(func() { openverseURL = before })
	source := slotDoc
	if len(design) > 0 {
		source = design[0]
	}
	doc, err := ble.Parse(strings.NewReader(source), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	path := filepath.Join(t.TempDir(), "home.ble")
	h := newTestHost(nil)
	h.RegisterSession("", path, s)
	return h, s, path
}

func callFindImage(h *Host, path, query string) (any, error) {
	payload, _ := json.Marshal(map[string]any{"filePath": path, "nodeId": "hero", "query": query})
	return h.callFrom("", "find_image", payload)
}

func TestFindImageFillsTheSlotAndKeepsTheCredit(t *testing.T) {
	srv := pictureServer(t)
	h, s, path := findImageHost(t, srv.URL+"/search/")
	for _, query := range []string{"loaf", "gone"} {
		if _, err := callFindImage(h, path, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		hero := s.Doc.FindLocal("hero")
		if _, empty := s.Doc.EmptyPictureSlot(hero, s.Doc.ThemeAt(s.FindPath("hero"))); empty {
			t.Fatalf("%s: slot still empty: %v", query, hero.Value("fill"))
		}
		credit, ok := hero.PictureCredit()
		if !ok || credit.Author != "A. Baker" || credit.Licence != "BY 2.0" || credit.Source != srv.URL+"/about/loaf.png" {
			t.Fatalf("%s: credit = %+v", query, credit)
		}
		if _, ok := hero.PictureSlot(); !ok {
			t.Fatalf("%s: the slot lost its direction", query)
		}
	}
	m, err := exportForAgents(s, path, t.TempDir(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Credits) != 1 || m.Credits[0].Author != "A. Baker" {
		t.Fatalf("manifest credits = %+v", m.Credits)
	}
	// a picture put in its place by hand is not the one credited
	s.Doc.FindLocal("hero").Set("fill", []any{map[string]any{"type": "image", "url": "assets/other.png", "mode": "cover"}})
	if credit, ok := s.Doc.FindLocal("hero").PictureCredit(); ok {
		t.Fatalf("replaced picture still credited to %+v", credit)
	}
}

func TestFindImageLeavesTheSlotWhenNothingUsableArrives(t *testing.T) {
	srv := pictureServer(t)
	before := maxPictureBytes
	maxPictureBytes = 1024
	t.Cleanup(func() { maxPictureBytes = before })
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for _, c := range []struct{ name, search, query, want string }{
		{"wrong content type", srv.URL + "/search/", "page", "not a picture"},
		{"oversize file", srv.URL + "/search/", "huge", "larger than"},
		{"no match", srv.URL + "/search/", "nothing", "no freely licensed picture"},
		{"network failure", closed.URL + "/search/", "loaf", "search pictures"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, s, path := findImageHost(t, c.search)
			_, err := callFindImage(h, path, c.query)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want %q", err, c.want)
			}
			hero := s.Doc.FindLocal("hero")
			if _, empty := s.Doc.EmptyPictureSlot(hero, s.Doc.ThemeAt(s.FindPath("hero"))); !empty {
				t.Fatalf("slot was filled: %v", hero.Value("fill"))
			}
			if _, ok := hero.PictureCredit(); ok || s.WS.UndoDepth() != 0 {
				t.Fatal("a failed search changed the design")
			}
		})
	}
}

func TestFindImageRespectsTheSetting(t *testing.T) {
	srv := pictureServer(t)
	h, s, path := findImageHost(t, srv.URL+"/search/")
	dir, err := appdata.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := jsonfile.New(filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	values, err := appsettings.New(store, PrefImageSearch)
	if err != nil {
		t.Fatal(err)
	}
	if err := appsettings.Set(context.Background(), values, PrefImageSearch, false); err != nil {
		t.Fatal(err)
	}
	if _, err := callFindImage(h, path, "loaf"); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("error = %v, want the setting named", err)
	}
	if s.WS.UndoDepth() != 0 {
		t.Fatal("the design changed with search turned off")
	}
}

func TestFindImageFillsASlotInsideAnInstance(t *testing.T) {
	srv := pictureServer(t)
	h, s, path := findImageHost(t, srv.URL+"/search/", `{"version":"1","children":[
{"type":"frame","id":"card","reusable":true,"width":200,"height":200,"layout":"vertical","children":[
 {"type":"rectangle","id":"card-photo","width":200,"height":150,"fill":"#DDDDDD","blueline":{"picture":"A bowl of soup"}}]},
{"type":"ref","id":"c1","ref":"card","x":300}]}`)
	payload, _ := json.Marshal(map[string]any{"filePath": path, "nodeId": "c1/card-photo", "query": "loaf"})
	if _, err := h.callFrom("", "find_image", payload); err != nil {
		t.Fatal(err)
	}
	photo := s.Layout().Find("c1/card-photo")
	if credit, ok := photo.Node.PictureCredit(); !ok || credit.Author != "A. Baker" {
		t.Fatalf("instance photo credit %+v, fill %v", credit, photo.Node.Value("fill"))
	}
	if _, empty := s.Doc.EmptyPictureSlot(s.Doc.FindLocal("card-photo"), s.Doc.DefaultTheme()); !empty {
		t.Fatal("the component's own slot was filled")
	}
}
