package agent

import "testing"

func TestClassify(t *testing.T) {
	tests := []struct {
		name   string
		kind   Kind
		server string
	}{
		{"Bash", KindCommand, ""},
		{"NotebookRead", KindRead, ""},
		{"MultiEdit", KindEdit, ""},
		{"Glob", KindSearch, ""},
		{"WebFetch", KindFetch, ""},
		{"Skill", KindSkill, ""},
		{"mcp__blueline__execute", KindDesign, ""},
		{"mcp__github__create_issue", KindMCP, "github"},
		{"mcp__broken", "", ""},
		{"Task", "", ""},
		{"Agent", "", ""},
	}
	for _, tt := range tests {
		kind, server := classify(tt.name)
		if kind != tt.kind || server != tt.server {
			t.Errorf("classify(%q) = %q, %q; want %q, %q", tt.name, kind, server, tt.kind, tt.server)
		}
	}
}

func TestLineDiff(t *testing.T) {
	tests := []struct {
		name           string
		old, new       string
		diff           string
		added, removed int
	}{
		{"snippet", "foo()", "bar()\nbaz()", "-foo()\n+bar()\n+baz()", 2, 1},
		{"new file", "", "a\nb", "+a\n+b", 2, 0},
		{
			"whole file middle change", "1\n2\n3\n4\n5\n6\n7", "1\n2\n3\nX\n5\n6\n7",
			" 2\n 3\n-4\n+X\n 5\n 6", 1, 1,
		},
		{"identical", "a", "a", "", 0, 0},
	}
	for _, tt := range tests {
		diff, added, removed := lineDiff(tt.old, tt.new)
		if diff != tt.diff || added != tt.added || removed != tt.removed {
			t.Errorf("%s: got %q +%d -%d; want %q +%d -%d", tt.name, diff, added, removed, tt.diff, tt.added, tt.removed)
		}
	}
}

func TestCallMergeKeepsEarlierFields(t *testing.T) {
	code := 2
	call := Call{Kind: KindCommand, Input: "{}", Output: "out", ExitCode: &code, Diff: "+a", Added: 1}
	merged := call.Merge(Call{Status: ToolDone})
	if merged.Kind != KindCommand || merged.Input != "{}" || merged.Output != "out" ||
		merged.ExitCode != &code || merged.Diff != "+a" || merged.Added != 1 {
		t.Errorf("empty update dropped fields: %+v", merged)
	}
	merged = call.Merge(Call{Diff: "-b", Removed: 1, Output: "new"})
	if merged.Diff != "-b" || merged.Added != 0 || merged.Removed != 1 || merged.Output != "new" {
		t.Errorf("update did not replace: %+v", merged)
	}
}
