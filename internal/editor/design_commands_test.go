package editor

import (
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

func TestDesignCommandsAreThePassesInPassesMd(t *testing.T) {
	passes := toolhost.ReadSkill("passes.md")
	_, reporting, _ := strings.Cut(passes, "## Passes that report")
	reporting, _, _ = strings.Cut(reporting, "## Passes that change")
	verbs := func(text string) []string {
		rows := regexp.MustCompile("(?m)^\\| `([a-z]+)` \\|").FindAllStringSubmatch(text, -1)
		verbs := make([]string, 0, len(rows))
		for _, m := range rows {
			verbs = append(verbs, m[1])
		}
		slices.Sort(verbs)
		return verbs
	}
	offered, commentOnly := make([]string, 0, len(designCommands)), []string{}
	for _, c := range designCommands {
		offered = append(offered, c.verb)
		if c.group == reviewGroup {
			commentOnly = append(commentOnly, c.verb)
		}
	}
	slices.Sort(offered)
	slices.Sort(commentOnly)
	if defined := verbs(passes); !slices.Equal(offered, defined) {
		t.Fatalf("the menus offer %v, passes.md defines %v", offered, defined)
	}
	if defined := verbs(reporting); !slices.Equal(commentOnly, defined) {
		t.Fatalf("the menu marks %v as comments only, passes.md has %v report", commentOnly, defined)
	}
	for _, verb := range append(slices.Clone(canvasCommands), "bolder", "quieter") {
		commandFor(verb)
	}
}

func TestSlashMenuInsertsADesignCommand(t *testing.T) {
	appPrefs.Skills = nil
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)

	a.agent.prompt = "make it /pol"
	settle(tt)
	if tt.HasText("Polish") {
		t.Fatal("a / inside the message opened the menu")
	}
	a.agent.prompt = "/pol"
	settle(tt)
	if !tt.HasText("Polish") || tt.HasText("Critique") || tt.HasText("Implement design") {
		t.Fatalf("typed query did not filter the menu: %v", tt.Texts())
	}
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.agent.prompt != "/polish " || a.agent.skillMenuOpen() {
		t.Fatalf("Enter left prompt %q, menu open %v", a.agent.prompt, a.agent.skillMenuOpen())
	}

	a.agent.prompt = "/dir"
	settle(tt)
	if !tt.HasText("Explore directions") {
		t.Fatal("a design with no system is not offered directions")
	}
	tt.Key(0, ui.KeyEscape)
	if a.agent.skillMenuOpen() {
		t.Fatal("Esc left the menu open")
	}
}

func TestSlashMenuKeepsTheHighlightedRowInView(t *testing.T) {
	appPrefs.Skills = nil
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	a.agent.prompt = "/"
	settle(tt)
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	skills, commands := a.slashRows()
	for range len(skills) + len(commands) - 1 {
		tt.Key(0, ui.KeyDown)
		settle(tt)
	}
	c := commands[len(commands)-1]
	// a row scrolled out of the menu cannot be clicked
	if err := tt.Click(c.label + ": " + c.hint); err != nil {
		t.Fatalf("highlighted %q is out of view: %v", c.verb, err)
	}
	settle(tt)
	if a.agent.prompt != "/"+c.verb+" " {
		t.Fatalf("prompt %q after choosing %q", a.agent.prompt, c.verb)
	}
}

func TestCanvasDesignCommandKeepsTheMessageBeingWritten(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	a.agent.prompt = "a draft"
	a.cv.Doc.Find("one").Set("name", "Direction / Harbour")
	tt.RightClickAt(pt(r.X+150, r.Y+50))
	tt.Advance(200 * time.Millisecond)
	for _, item := range []string{"Use this direction", "Critique", "Variants", "Bolder", "Quieter"} {
		if !tt.HasText(item) {
			t.Fatalf("menu lacks %q: %v", item, tt.Texts())
		}
	}
	if err := tt.Click("Variants"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if a.sidebarTab != "Agent" || a.agent.prompt != "a draft" || a.canvasMenu.open {
		t.Fatalf("tab %q, prompt %q, menu open %v", a.sidebarTab, a.agent.prompt, a.canvasMenu.open)
	}
}
