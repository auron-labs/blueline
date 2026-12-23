package ble

import (
	"path/filepath"
	"testing"
)

func TestRebaseImageURLsKeepsTheSameFile(t *testing.T) {
	root := t.TempDir()
	kit, dest := filepath.Join(root, "kit"), filepath.Join(root, "screens")
	props := map[string]any{
		"fill":   map[string]any{"type": "image", "url": "./image.png"},
		"stroke": map[string]any{"fill": map[string]any{"type": "image", "url": "$photo"}},
	}
	got := rebaseImageURLs(props, kit, dest).(map[string]any)
	if url := got["fill"].(map[string]any)["url"]; url != "../kit/image.png" {
		t.Errorf("relative url = %v", url)
	}
	if url := got["stroke"].(map[string]any)["fill"].(map[string]any)["url"]; url != "$photo" {
		t.Errorf("bound url = %v", url)
	}
	if props["fill"].(map[string]any)["url"] != "./image.png" {
		t.Error("source props changed")
	}
	abs := rebaseImageURLs(props, kit, "").(map[string]any)
	if url := abs["fill"].(map[string]any)["url"]; url != filepath.ToSlash(filepath.Join(kit, "image.png")) {
		t.Errorf("absolute url = %v", url)
	}
}
