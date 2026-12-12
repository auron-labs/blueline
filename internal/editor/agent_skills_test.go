package editor

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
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

	_ = os.Remove(file)
	if _, err := a.skillPrompt(&skill); err == nil || !strings.Contains(err.Error(), file) {
		t.Fatalf("missing skill must name its file: %v", err)
	}
}

func TestAddSkillRejectsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "notes.md")
	_ = os.WriteFile(other, []byte("x"), 0o644)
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
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	if tt.HasText("Design system from code") {
		t.Fatal("menu open before asking for it")
	}

	a.agent.prompt = "/to"
	settle(tt)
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
	settle(tt)
	if !tt.HasText("Skill: tone") {
		t.Fatal("chosen skill missing from composer")
	}
	if err := tt.Click("Remove skill from request"); err != nil || a.agent.skill != nil {
		t.Fatalf("skill not removed: %v", err)
	}

	if err := tt.Click("Commands and skills"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Design system from code") || !tt.HasText("tone") {
		t.Fatal("control did not list the skills")
	}
	a.agent.prompt = "/tone"
	settle(tt)
	if err := tt.Click("Remove skill tone from the menu"); err != nil || len(appPrefs.Skills) != 0 {
		t.Fatalf("added skill not removed from the menu: %v", err)
	}
	a.agent.prompt = ""
	for _, focus := range []string{"Message to agent", "Use skill Design system from code"} {
		a.agent.skillMenu = true
		settle(tt)
		if err := tt.Focus(focus); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEscape)
		if a.agent.skillMenuOpen() {
			t.Fatalf("Esc left the menu open with focus on %q", focus)
		}
	}
}

func TestSlashMenuHighlightsTheFirstMatchOfANewQuery(t *testing.T) {
	appPrefs.Skills = nil
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	a.agent.prompt = "/"
	settle(tt)
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tt.Key(0, ui.KeyDown)
		settle(tt)
	}
	a.agent.prompt = "/de"
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	if a.agent.skill == nil || *a.agent.skill != designSystemSkill {
		t.Fatalf("Enter chose %+v, prompt %q", a.agent.skill, a.agent.prompt)
	}
}

func TestSlashMenuOpenedByItsControlIgnoresTheDraft(t *testing.T) {
	appPrefs.Skills = nil
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	a.agent.prompt = "a draft"
	settle(tt)
	if err := tt.Click("Commands and skills"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Design system from code") || !tt.HasText("Critique") {
		t.Fatalf("the draft filtered the menu: %v", tt.Texts())
	}
}

func TestSlashMenuLeavesTheKeyboardInTheMessage(t *testing.T) {
	appPrefs.Skills = nil
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("Commands and skills")
	tt.Key(0, ui.KeyDown)
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.agent.skill == nil || *a.agent.skill != pickableBundledSkills[1] {
		t.Fatalf("Enter after opening by the control chose %+v", a.agent.skill)
	}
	click("Commands and skills")
	click("Polish: Fix spacing and alignment")
	tt.Type("the header")
	settle(tt)
	if a.agent.prompt != "/polish the header" {
		t.Fatalf("after clicking a command the message is %q", a.agent.prompt)
	}
	click("Commands and skills")
	tt.Type(" and footer")
	settle(tt)
	if a.agent.skillMenuOpen() || a.agent.prompt != "/polish the header and footer" {
		t.Fatalf("writing on left the menu open: %v, message %q", a.agent.skillMenuOpen(), a.agent.prompt)
	}
}

func TestChosenSkillIsWordedAsTheUsersChoice(t *testing.T) {
	a := &editorApp{}
	skill, err := a.skillPrompt(&pickableBundledSkills[0])
	if err != nil || !strings.Contains(skill, "Design system from code") || !strings.Contains(skill, "Skill chosen by the user") {
		t.Fatalf("skill prompt %q: %v", skill, err)
	}
	if none, err := a.skillPrompt(nil); err != nil || none != "" {
		t.Fatalf("a request without a skill carries %q: %v", none, err)
	}
}
