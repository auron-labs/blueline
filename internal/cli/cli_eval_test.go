package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEvalRunsBriefsAndMeasuresThem(t *testing.T) {
	installFakeCodex(t, "eval")
	briefs := filepath.Join(t.TempDir(), "briefs.json")
	if err := os.WriteFile(briefs, []byte(`[
		{"id": "login", "prompt": "design a login", "tags": ["daily", "pair:login"]},
		{"id": "login-again", "prompt": "design a login", "tags": ["daily", "pair:login"]},
		{"id": "skipped", "prompt": "not run", "tags": ["weekly"]}
	]`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "base")
	stdout, stderr, code := runCLI(t, "", "eval", "--briefs", briefs, "--tags", "daily", "--out", out, "--label", "base")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != filepath.Join(out, "summary.md") {
		t.Fatalf("stdout=%q, want the summary path", stdout)
	}

	run := filepath.Join(out, "login-1")
	for _, file := range []string{".blueline/login.ble", "agent.log", "tools.json", "frames/login/manifest.json"} {
		if _, err := os.Stat(filepath.Join(run, file)); err != nil {
			t.Fatalf("run is missing %s: %v", file, err)
		}
	}
	if pngs, _ := filepath.Glob(filepath.Join(run, "frames", "login", "*.png")); len(pngs) != 1 {
		t.Fatalf("want one PNG per top-level frame, got %v", pngs)
	}
	if _, err := os.Stat(filepath.Join(out, "skipped-1")); err == nil {
		t.Fatal("a brief without the tag was run")
	}

	var m runMetrics
	readJSON(t, filepath.Join(run, "metrics.json"), &m)
	if len(m.Pages) != 1 || m.Pages[0].Hex != "#f7f1e8" || !warmNearWhite(&m.Pages[0]) {
		t.Fatalf("pages = %+v, want the cream frame", m.Pages)
	}
	if m.Accent == nil || m.Accent.Hex != "#c0532d" || m.Accent.AreaShare <= 0 || m.Accent.AreaShare >= 0.1 {
		t.Fatalf("accent = %+v, want the terracotta button covering a small share", m.Accent)
	}
	if !slices.Equal(m.SkillsRead, []string{"craft.md"}) || !slices.Equal(m.Fonts, []string{"monospace", "serif"}) {
		t.Fatalf("skills %v, fonts %v", m.SkillsRead, m.Fonts)
	}
	if !slices.Equal(m.FontSizes, []float64{16, 32}) || !slices.Equal(m.CornerRadii, []float64{8}) || m.StrokedFrameShare != 1 {
		t.Fatalf("sizes %v, radii %v, stroked %v", m.FontSizes, m.CornerRadii, m.StrokedFrameShare)
	}

	var s evalSummary
	readJSON(t, filepath.Join(out, "summary.json"), &s)
	if len(s.Runs) != 2 || s.WarmNearWhite != 1 || s.PageBands["light 60-90"] != 2 || s.AccentHues["30-60"] != 2 {
		t.Fatalf("summary = %+v", s)
	}
	if differ, ok := s.Pairs["login"]; !ok || differ {
		t.Fatalf("pairs = %v, want the identical pair reported as not differing", s.Pairs)
	}

	stdout, stderr, code = runCLI(t, "", "eval", "compare", out, out)
	if code != 0 || !strings.Contains(stdout, "100%") || !strings.Contains(stdout, "read craft.md") {
		t.Fatalf("compare: exit %d\n%s%s", code, stdout, stderr)
	}

	if s.Advisory == 0 || s.Runs[0].Advisory == 0 {
		t.Fatalf("the cream page with a terracotta accent was not counted as advisory: %+v", s)
	}
	// Measuring again with the same build gives the same summary.
	if stdout, stderr, code := runCLI(t, "", "eval", "measure", out); code != 0 || strings.TrimSpace(stdout) != filepath.Join(out, "summary.md") {
		t.Fatalf("measure: exit %d\n%s%s", code, stdout, stderr)
	}
	var again evalSummary
	readJSON(t, filepath.Join(out, "summary.json"), &again)
	if again.Advisory != s.Advisory || again.Label != "base" || len(again.Runs) != 2 || again.Runs[0].Brief != "login" {
		t.Fatalf("after measure: %+v, before: %+v", again, s)
	}
	readJSON(t, filepath.Join(run, "metrics.json"), &m)
	if !slices.Equal(m.SkillsRead, []string{"craft.md"}) || m.Brief != "login" {
		t.Fatalf("measure lost what the run recorded: %+v", m)
	}

	if _, stderr, code := runCLI(t, "", "eval", "--briefs", briefs, "--out", out); code != exitUsage || !strings.Contains(stderr, "not empty") {
		t.Fatalf("reusing --out: exit %d\n%s", code, stderr)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
