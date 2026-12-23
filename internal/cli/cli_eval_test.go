package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The eval harness runs its briefs through the agent command's headless run,
// and keeps what that run reports.
func TestEvalRunsBriefsThroughTheAgentCommand(t *testing.T) {
	installFakeCodex(t, "eval")
	briefs := filepath.Join(t.TempDir(), "briefs.json")
	if err := os.WriteFile(briefs, []byte(`[{"id": "login", "prompt": "design a login"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "base")
	stdout, stderr, code := runCLI(t, "", "eval", "--briefs", briefs, "--out", out)
	if code != 0 || strings.TrimSpace(stdout) != filepath.Join(out, "summary.md") {
		t.Fatalf("exit %d, stdout %q\n%s", code, stdout, stderr)
	}
	run := filepath.Join(out, "login-1")
	for _, file := range []string{".blueline/login.ble", "agent.log", "tools.json", "frames/login/manifest.json"} {
		if _, err := os.Stat(filepath.Join(run, file)); err != nil {
			t.Fatalf("run is missing %s: %v", file, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(run, "metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Exit       int      `json:"exit"`
		SkillsRead []string `json:"skillsRead"`
		Activity   struct {
			ToolCalls int `json:"toolCalls"`
			Usage     struct {
				InputTokens  int64 `json:"inputTokens"`
				OutputTokens int64 `json:"outputTokens"`
			} `json:"usage"`
		} `json:"activity"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Exit != 0 || !slices.Equal(m.SkillsRead, []string{"craft.md"}) || m.Activity.ToolCalls != 3 ||
		m.Activity.Usage.InputTokens != 1200 || m.Activity.Usage.OutputTokens != 300 {
		t.Fatalf("metrics = %+v", m)
	}
}
