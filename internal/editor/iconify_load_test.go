package editor

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCommittedEditStartsIconifyLoad(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	const name = "mdi:editor-edit-load"
	requested := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case requested <- struct{}{}:
		default:
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`)
	}))
	t.Cleanup(server.Close)
	prev := icons.IconifyAPI
	icons.IconifyAPI = server.URL
	t.Cleanup(func() { icons.IconifyAPI = prev })

	cv := newCanvas(ble.NewDocument())
	posted := make(chan func(), 4)
	cv.runOnMain = func(f func()) { posted <- f }
	changed := false
	cv.AfterEdit = canvasAfterEdit(cv, func() { changed = true })
	err := cv.WS.EditSimple("Add icon", func(d *ble.Document) {
		d.AddChild(nil, ble.NewNode("icon", "icon", map[string]any{"x": 0., "y": 0., "width": 24., "height": 24., "library": "mdi", "icon": strings.TrimPrefix(name, "mdi:")}))
	})
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("the document was not marked changed")
	}
	select {
	case <-requested:
	case <-time.After(2 * time.Second):
		t.Fatal("no Iconify request followed the committed edit")
	}
	for icons.IconifyStatusOf(name).State != icons.IconifyReady {
		select {
		case arrived := <-posted:
			arrived()
		case <-time.After(2 * time.Second):
			t.Fatalf("icon status after the request = %+v", icons.IconifyStatusOf(name))
		}
	}
}
