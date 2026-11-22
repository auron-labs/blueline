//go:build !js

package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projectlock"
	"encoding/json"
	"testing"
)

func TestProjectHeldByAnotherSessionIsRefused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	key := ble.CanonicalDocumentPath(root)
	web, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindWeb})
	if err != nil {
		t.Fatal(err)
	}
	if err := holdProject(key); !projectlock.IsHeld(err) {
		t.Fatalf("holdProject while a browser has it = %v, want it refused", err)
	}
	if _, err := appToolsHandler("c", root, "list_designs", json.RawMessage(`{}`)); !projectlock.IsHeld(err) {
		t.Fatalf("a tool call while a browser has it = %v, want it refused", err)
	}
	if err := web.Release(); err != nil {
		t.Fatal(err)
	}

	if err := holdProject(key); err != nil {
		t.Fatalf("holdProject once free: %v", err)
	}
	if _, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindWeb}); !projectlock.IsHeld(err) {
		t.Fatalf("a browser while the app holds it = %v, want it refused", err)
	}
	letGoOfProject(key)
	again, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindWeb})
	if err != nil {
		t.Fatalf("a browser once the app let go: %v", err)
	}
	if err := again.Release(); err != nil {
		t.Fatal(err)
	}
}
