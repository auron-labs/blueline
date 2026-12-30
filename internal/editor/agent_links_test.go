package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func testDesigns(names ...string) []projects.Design {
	designs := make([]projects.Design, 0, len(names))
	for _, n := range names {
		designs = append(designs, projects.Design{Path: "/p/.blueline/" + n})
	}
	return designs
}

func TestLinkDesigns(t *testing.T) {
	designs := testDesigns("My Project File.ble", "Home.ble", "Home.lib.ble")
	tests := []struct {
		name, in, want string
		plain          bool
	}{
		{"name with spaces", "Open My Project File.ble now", "Open [My Project File\\.ble](design:My%20Project%20File.ble) now", false},
		{"case-insensitive", "see home.ble.", "see [home\\.ble](design:home.ble).", false},
		{"folder prefix", "in .blueline/Home.ble:", "in [\\.blueline\\/Home\\.ble](design:Home.ble):", false},
		{"longest name wins", "Home.lib.ble", "[Home\\.lib\\.ble](design:Home.lib.ble)", false},
		{"code stays code", "`Home.ble` and ```\nHome.ble\n```", "`Home.ble` and ```\nHome.ble\n```", false},
		{"unterminated code", "text `Home.ble", "text `Home.ble", false},
		{"already linked", "[Home.ble](x) and [Home.ble]", "[Home.ble](x) and [Home.ble]", false},
		{"part of a longer word", "NotHome.ble Home.bleh other/Home.ble", "NotHome.ble Home.bleh other/Home.ble", false},
		{"unknown design", "Missing.ble", "Missing.ble", false},
		{"typed text shows as typed", "*Home.ble*\nnext", "\\*[Home\\.ble](design:Home.ble)\\*\\\nnext", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := linkDesigns(tt.in, designs, tt.plain)
			if got != tt.want || found != (got != escapeIfPlain(tt.in, tt.plain)) {
				t.Errorf("linkDesigns(%q) = %q, %v; want %q", tt.in, got, found, tt.want)
			}
		})
	}
}

func escapeIfPlain(s string, plain bool) string {
	if plain {
		return escapeMarkdown(s)
	}
	return s
}

func TestDesignForLink(t *testing.T) {
	designs := testDesigns("My Project File.ble")
	for _, dest := range []string{"design:My%20Project%20File.ble", ".blueline/My Project File.ble", "/p/.blueline/My%20Project%20File.ble"} {
		if d, ok := designForLink(designs, dest); !ok || d.Path != designs[0].Path {
			t.Errorf("designForLink(%q) = %v, %v", dest, d.Path, ok)
		}
	}
	if _, ok := designForLink(designs, "https://example.com/Other.ble"); ok {
		t.Error("linked an unknown file")
	}
}

func TestDesignsOfOneNameAreToldApartByFolder(t *testing.T) {
	designs := testDesigns("Home.ble", "mobile/Home.ble")
	designs[1].Folder = "mobile"
	text, _ := linkDesigns("see .blueline/mobile/Home.ble", designs, false)
	if !strings.Contains(text, "(design:mobile%2FHome.ble)") {
		t.Errorf("linked %q", text)
	}
	for dest, want := range map[string]projects.Design{
		"design:Home.ble":              designs[0],
		"design:mobile%2FHome.ble":     designs[1],
		"/p/.blueline/mobile/Home.ble": designs[1],
	} {
		if d, ok := designForLink(designs, dest); !ok || d.Path != want.Path {
			t.Errorf("designForLink(%q) = %v, %v", dest, d.Path, ok)
		}
	}
}

func TestAgentChatLinksDesignNames(t *testing.T) {
	for _, tc := range []struct {
		name    string
		designs []projects.Design
		linked  bool
		text    string // the text the pointer moves over
	}{
		{"known design", testDesigns("My Project File.ble"), true, "My Project File.ble"},
		{"unknown design", nil, false, "Updated My Project File.ble"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &editorApp{cv: newCanvas(ble.NewDocument())}
			a.nav.designs = tc.designs
			a.agent.conversation().Messages = []agentchat.Message{
				{Role: agentchat.RolePerson, Text: "Open My Project File.ble"},
				{Role: agentchat.RoleAgent, Text: "Updated **My Project File.ble**"},
			}
			tt := newTester(func() { a.agentView() }, 320, 720)
			if tt.HasText("design:") || tt.HasText("](") {
				t.Fatalf("link syntax leaked into the transcript: %v", tt.Texts())
			}
			rect, ok := tt.Find(tc.text)
			// A linked name is part of its paragraph's text: assistive technology tells where it is.
			if link, found := tt.AccessByRole(ui.RoleLink, ""); found && tc.linked {
				rect, ok = link.Bounds, true
			}
			if !ok {
				t.Fatalf("design name missing: %v", tt.Texts())
			}
			tt.MoveTo(pt(rect.X+rect.W/2, rect.Y+rect.H/2))
			if got := tt.Cursor() == style.CursorPointer; got != tc.linked {
				t.Errorf("pointer over the name = %v, want %v", got, tc.linked)
			}
		})
	}
}

func TestAMessageBeingWrittenLinksItsDesignsOnceItIsDone(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.nav.designs = testDesigns("Home.ble")
	p := a.panel()
	p.running, p.turn = true, agentchat.NewTurn(time.Now())
	p.turn.Apply(agent.Event{Text: "Updating Home.ble", NewMessage: true}, time.Now())
	tt := newTester(func() { a.agentView() }, 320, 720)
	p.turn.Apply(agent.Event{Text: " now."}, time.Now())
	settle(tt)
	tt.Advance(time.Second)
	if !tt.HasText("Updating Home.ble now.") {
		t.Fatalf("the message does not follow its text: %v", tt.Texts())
	}
	p.turn.Apply(agent.Event{Call: &agent.Call{ID: "1", Name: "execute", Kind: agent.KindDesign, Status: agent.ToolRunning}}, time.Now())
	settle(tt)
	tt.Advance(time.Second)
	if _, linked := tt.AccessByRole(ui.RoleLink, ""); !linked || !tt.HasText("Updating Home.ble now.") {
		t.Fatalf("the finished message has no link: %v", tt.Texts())
	}
}
