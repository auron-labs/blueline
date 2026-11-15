package editor

import (
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"os"
	"path/filepath"
	"testing"
)

func TestMentionAt(t *testing.T) {
	for _, tc := range []struct {
		prompt    string
		caret     int
		start     int
		query     string
		triggered bool
	}{
		{"@", 1, 0, "", true},
		{"match @log", 10, 6, "log", true},
		{"match @log and more", 10, 6, "log", true},
		{"mail me at a@b", 14, 0, "", false},
		{"@login done", 11, 0, "", false},
		{"héllo @lo", 9, 6, "lo", true},
		{"no mention", 10, 0, "", false},
	} {
		start, query, ok := mentionAt(tc.prompt, tc.caret)
		if ok != tc.triggered || (ok && (start != tc.start || query != tc.query)) {
			t.Errorf("mentionAt(%q, %d) = %d, %q, %v; want %d, %q, %v", tc.prompt, tc.caret, start, query, ok, tc.start, tc.query, tc.triggered)
		}
	}
}

func TestMentionCandidatesListDesignsThenFiles(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".blueline/login.ble")
	write(".blueline/notes.md")
	write("docs/brief.md")
	write("node_modules/pkg/index.js")
	write(".git/config")
	write("stray.ble")

	candidates := mentionCandidates(root, &projects.Project{Name: "p", Path: root})
	got := make([]string, 0, len(candidates))
	for _, c := range candidates {
		got = append(got, c.rel)
	}
	want := []string{".blueline/login.ble", "docs/brief.md"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

func TestReferencedMentions(t *testing.T) {
	root := "proj"
	attached := []toolhost.Attachment{{Path: filepath.Join(root, "docs", "brief.md")}}
	files, designs := referencedMentions(root,
		[]string{".blueline/login.ble", "docs/brief.md", "src/app.go", "removed.txt"},
		"match @.blueline/login.ble with @src/app.go and @docs/brief.md",
		attached)
	if len(designs) != 1 || designs[0] != filepath.Join(root, ".blueline", "login.ble") {
		t.Errorf("designs = %v", designs)
	}
	if len(files) != 1 || files[0].Path != filepath.Join(root, "src", "app.go") {
		t.Errorf("files = %v; want only src/app.go (brief.md is attached already, removed.txt is no longer in the request)", files)
	}
}
