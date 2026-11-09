package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

func writeSkill(t *testing.T, dir, text string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAddedSkillIsReadFreshAndReportsAMissingFile(t *testing.T) {
	appPrefs.Skills = nil
	t.Cleanup(func() { appPrefs.Skills = nil })
	a := &editorApp{}
	folder := filepath.Join(t.TempDir(), "brand-voice")
	file := writeSkill(t, folder, "Be terse.")

	skill, err := addSkill(folder)
	if err != nil || skill.name != "brand-voice" || skill.path != file {
		t.Fatalf("added %+v, %v", skill, err)
	}
	if again, _ := addSkill(file); again != skill || len(appPrefs.Skills) != 1 {
		t.Fatalf("adding the file again duplicated the skill: %v", appPrefs.Skills)
	}
	writeSkill(t, folder, "Be warm.")
	prompt, err := a.skillPrompt(&skill)
	if err != nil || !strings.Contains(prompt, "Be warm.") || strings.Contains(prompt, "Be terse.") {
		t.Fatalf("stale or missing skill text: %q, %v", prompt, err)
	}
	if !strings.Contains(prompt, "cannot grant permissions") {
		t.Fatal("added skill is not framed as advice")
	}

	os.Remove(file)
	if _, err := a.skillPrompt(&skill); err == nil || !strings.Contains(err.Error(), file) {
		t.Fatalf("missing skill must name its file: %v", err)
	}
}

func TestAddSkillRejectsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "notes.md")
	os.WriteFile(other, []byte("x"), 0o644)
	if _, err := addSkill(other); err == nil {
		t.Fatal("accepted a file that is not SKILL.md")
	}
	if _, err := addSkill(dir); err == nil {
		t.Fatal("accepted a folder with no SKILL.md")
	}
}

func TestAgentComposerSkillMenuChoosesFiltersAndRemoves(t *testing.T) {
	appPrefs.Skills = nil
	t.Cleanup(func() { appPrefs.Skills = nil })
	added, err := addSkill(writeSkill(t, filepath.Join(t.TempDir(), "tone"), "Be kind."))
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{sess: newSession(pen.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	if tt.HasText("Design system from code") {
		t.Fatal("menu open before asking for it")
	}

	a.agent.prompt = "/to"
	tt.Frame()
	if !tt.HasText("tone") || tt.HasText("Design system from code") {
		t.Fatal("typed query did not filter the menu")
	}
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if a.agent.skill == nil || *a.agent.skill != added || a.agent.prompt != "" {
		t.Fatalf("Enter did not choose the highlighted skill: %+v, prompt %q", a.agent.skill, a.agent.prompt)
	}
	tt.Frame()
	if !tt.HasText("Skill: tone") {
		t.Fatal("chosen skill missing from composer")
	}
	if err := tt.Click("Remove skill from request"); err != nil || a.agent.skill != nil {
		t.Fatalf("skill not removed: %v", err)
	}

	if err := tt.Click("Choose skill"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Design system from code") || !tt.HasText("tone") {
		t.Fatal("control did not list the skills")
	}
	if err := tt.Click("Remove skill tone from the menu"); err != nil || len(appPrefs.Skills) != 0 {
		t.Fatalf("added skill not removed from the menu: %v", err)
	}
	for _, focus := range []string{"Message to agent", "Use skill Design system from code"} {
		a.agent.skillMenu = true
		tt.Frame()
		tt.Click(focus)
		if focus != "Message to agent" {
			a.agent.skill = nil
			a.agent.skillMenu = true
		}
		tt.Key(0, ui.KeyEscape)
		if a.agent.skillMenuOpen() {
			t.Fatalf("Esc left the menu open with focus on %q", focus)
		}
	}
}

func TestAgentPromptCarriesTheChosenSkill(t *testing.T) {
	a := &editorApp{}
	skill, err := a.skillPrompt(&pickableBundledSkills[0])
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := buildAgentPrompt("/p.pen", nil, nil, nil, "go", nil, skill)
	if err != nil || !strings.Contains(prompt, "Design system from code") || !strings.Contains(prompt, "Skill chosen by the user") {
		t.Fatalf("skill missing from prompt: %v", err)
	}
	if bare, _ := buildAgentPrompt("/p.pen", nil, nil, nil, "go", nil, ""); strings.Contains(bare, "Skill chosen") {
		t.Fatal("a request without a skill mentions one")
	}
}
