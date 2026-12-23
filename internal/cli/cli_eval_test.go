package cli

import (
	"blueline/internal/atomicfile"
	"blueline/internal/toolhost"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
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
	if a := m.Activity; a == nil || a.ToolCalls != 3 || a.Usage.InputTokens != 1200 || a.Usage.OutputTokens != 300 {
		t.Fatalf("agent activity = %+v", a)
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
	if !slices.Equal(m.SkillsRead, []string{"craft.md"}) || m.Brief != "login" || m.Prompt != "design a login" || m.Activity == nil || m.Activity.Usage.InputTokens != 1200 {
		t.Fatalf("measure lost what the run recorded: %+v", m)
	}

	if _, stderr, code := runCLI(t, "", "eval", "--briefs", briefs, "--out", out); code != exitUsage || !strings.Contains(stderr, "not empty") {
		t.Fatalf("reusing --out: exit %d\n%s", code, stderr)
	}
}

func TestEvalImportsSeedAndItsSystemBeforeRunningAgent(t *testing.T) {
	installFakeCodex(t, "eval-seed")
	briefs := filepath.Join(t.TempDir(), "briefs.json")
	source, err := filepath.Abs("../../fixtures/romlin.ble")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := filepath.Rel(filepath.Dir(briefs), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.WriteJSON(briefs, []evalBrief{{ID: "seeded", Prompt: "Rename the title", Seed: seed}}, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "base")
	if _, stderr, code := runCLI(t, "", "eval", "--briefs", briefs, "--out", out); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	run := filepath.Join(out, "seeded-1")
	var m runMetrics
	readJSON(t, filepath.Join(run, "metrics.json"), &m)
	if m.Exit != 0 || !slices.Equal(m.Designs, []string{"romlin.ble"}) || m.Seed != seed {
		t.Fatalf("seeded run = %+v", m)
	}
	doc, err := toolhost.LoadDesign(filepath.Join(run, ".blueline", "romlin.ble"))
	if err != nil {
		t.Fatal(err)
	}
	if title := doc.FindLocal("screen-title").Str("content"); title != "Purchased games" {
		t.Fatalf("seeded title = %q", title)
	}
	if system := doc.DesignSystemContext(); system == nil || system.Alias != "romlin" || system.Unavailable != "" {
		t.Fatalf("seeded design system = %+v", system)
	}
}

func TestEvalReviewMatchesTrialsAndBlindsRunSources(t *testing.T) {
	dirs := [2]string{filepath.Join(t.TempDir(), "baseline"), filepath.Join(t.TempDir(), "candidate")}
	images := make(map[string][]byte)
	name := "onboarding-1"
	for i, dir := range dirs {
		run := filepath.Join(dir, name)
		frames := filepath.Join(run, "frames", "named-design")
		if err := os.MkdirAll(frames, 0o755); err != nil {
			t.Fatal(err)
		}
		im := image.NewRGBA(image.Rect(0, 0, 1, 1))
		im.SetRGBA(0, 0, color.RGBA{R: uint8(i), A: 255})
		var data bytes.Buffer
		if err := png.Encode(&data, im); err != nil {
			t.Fatal(err)
		}
		images[run] = data.Bytes()
		if err := os.WriteFile(filepath.Join(frames, "01-variant-name.png"), data.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		metrics := runMetrics{Brief: "onboarding", Trial: 1}
		runs := []runSummary{{Brief: "onboarding", Trial: 1}}
		if i == 1 {
			metrics.Prompt = "Review the <five screens>"
			runs = append(runs, runSummary{Brief: "onboarding", Trial: 2})
		}
		if err := atomicfile.WriteJSON(filepath.Join(run, "metrics.json"), metrics, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := atomicfile.WriteJSON(filepath.Join(dir, "summary.json"), evalSummary{Label: filepath.Base(dir), Runs: runs}, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out := filepath.Join(t.TempDir(), "packet")
	stdout, stderr, code := runCLI(t, "", "eval", "review", dirs[0], dirs[1], "--out", out)
	if code != 0 || !strings.Contains(stderr, "omitted 0 from the first directory and 1 from the second") {
		t.Fatalf("review exit %d\n%s%s", code, stdout, stderr)
	}
	page, err := os.ReadFile(strings.TrimSpace(stdout))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(page, []byte("Review the &lt;five screens&gt;")) ||
		bytes.Contains(page, []byte("baseline")) || bytes.Contains(page, []byte("candidate")) ||
		bytes.Contains(page, []byte("variant-name")) || bytes.Contains(page, []byte("answer-key.json")) ||
		bytes.Contains(page, []byte("onboarding-2")) {
		t.Fatalf("review page revealed run metadata or omitted the brief: %s", page)
	}
	var key []reviewSources
	readJSON(t, filepath.Join(out, "answer-key.json"), &key)
	if len(key) != 1 || key[0].Run != name || key[0].A == key[0].B {
		t.Fatalf("unexpected answer key: %+v", key)
	}
	for side, source := range map[string]string{"A": key[0].A, "B": key[0].B} {
		image, err := os.ReadFile(filepath.Join(out, "review", name, side, "01.png"))
		if err != nil || !bytes.Equal(image, images[source]) {
			t.Fatalf("side %s does not match %s: %v", side, source, err)
		}
	}

	baseline := runMetrics{Brief: "onboarding", Trial: 1, Prompt: "A different exercise"}
	if err := atomicfile.WriteJSON(filepath.Join(dirs[0], name, "metrics.json"), baseline, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLI(t, "", "eval", "review", dirs[0], dirs[1], "--out", t.TempDir()); code != exitFailed || !strings.Contains(stderr, "different prompts or seeds") {
		t.Fatalf("review with mismatched prompts: exit %d\n%s", code, stderr)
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
