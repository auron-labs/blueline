package toolhost

import (
	"blueline/internal/session"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

const toolhostIconifySVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`

func TestHeadlessExecutePreloadsIconifyForCheckAndScreenshot(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, toolhostIconifySVG)
	}))
	defer server.Close()
	prev := session.IconifyAPI
	session.IconifyAPI = server.URL
	defer func() { session.IconifyAPI = prev }()

	call, _, h := headlessFixture(t)
	created, text := call("create_design", map[string]any{"name": "Icons"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	if _, text := call("execute", map[string]any{"filePath": path, "input": `doc.create("icon", {id: "home", width: 24, height: 24, library: "iconify", icon: "mdi:toolhost-home", fill: "#000000"})`}); text != "" {
		t.Fatal(text)
	}
	if requests.Load() != 1 {
		t.Fatalf("%d icon requests after execute, want 1", requests.Load())
	}
	checked, text := call("check_design", map[string]any{"filePath": path})
	if text != "" {
		t.Fatal(text)
	}
	for _, finding := range checked["findings"].([]any) {
		if finding.(map[string]any)["kind"] == "unknown-icon" {
			t.Fatalf("false unknown-icon finding: %v", finding)
		}
	}
	res, err := h.Call("get_screenshot", json.RawMessage(fmt.Sprintf(`{"filePath":%q}`, path)))
	if err != nil {
		t.Fatal(err)
	}
	image, ok := res.(*ImageResult)
	if !ok || image.MimeType != "image/png" || len(image.Data) == 0 {
		t.Fatalf("screenshot result %#v", res)
	}
}
