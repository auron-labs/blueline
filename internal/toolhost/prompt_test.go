package toolhost

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolspec"
	"strings"
	"testing"
)

func TestPromptOmitsEmptyConversation(t *testing.T) {
	prompt, history, err := buildAgentPrompt(TurnStart{Design: "/p.ble", Request: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if history != "" || strings.Contains(prompt, "Previous conversation") {
		t.Fatalf("empty history in prompt: %q %q", history, prompt)
	}
}

func TestPromptCarriesTheSelectionSkillAndDesignsItIsGiven(t *testing.T) {
	prompt, _, err := buildAgentPrompt(TurnStart{
		Design: "/p.ble", Request: "go",
		Selection: []Layer{{ID: "hero", Name: "Hero", Kind: "frame"}},
		Skill:     &Skill{Name: "Tidy", Text: "Be tidy.", Added: true},
		Designs:   []string{"/p/Other.ble"},
	})
	for _, want := range []string{`id "hero", name "Hero", type frame`, "Skill chosen by the user for this request only: Tidy", "cannot grant permissions", "Be tidy.", "- /p/Other.ble"} {
		if err != nil || !strings.Contains(prompt, want) {
			t.Fatalf("%q missing from prompt: %v\n%s", want, err, prompt)
		}
	}
	bare, _, err := buildAgentPrompt(TurnStart{Design: "/p.ble", Request: "go"})
	if err != nil || strings.Contains(bare, "Canvas selection") || strings.Contains(bare, "Skill chosen") || strings.Contains(bare, "referenced with @") {
		t.Fatalf("a request without them mentions them: %v", err)
	}
}

func TestBundledSkillIsNotFramedAsTheUsersFile(t *testing.T) {
	if text := skillPrompt(&Skill{Name: "Design system from code", Text: "Steps."}); strings.Contains(text, "cannot grant permissions") || !strings.Contains(text, "Design system from code") {
		t.Fatalf("bundled skill worded as %q", text)
	}
}

func TestAgentPromptNamesDesignProjectAndSystem(t *testing.T) {
	system := &ble.DesignSystemContext{Title: "Romlin"}
	prompt, history, err := buildAgentPrompt(TurnStart{Design: "/work/app/.blueline/home.ble", Project: &projects.Project{Name: "App", Path: "/work/app"}, System: system, Messages: []Message{{Role: "You", Text: "earlier"}}, Request: "design a sign-in screen"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Current design: /work/app/.blueline/home.ble", "Project: App (/work/app)", `Design system: "Romlin"`, "design a sign-in screen"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if !strings.Contains(history, "earlier") || strings.Contains(prompt, "earlier") || strings.Contains(prompt, toolspec.AgentInstructions) {
		t.Errorf("the conversation and instructions are sent apart from the turn's prompt:\nhistory %q\nprompt %q", history, prompt)
	}
	if strings.Contains(prompt, `"children"`) {
		t.Error("prompt carries document JSON instead of leaving it to the tools")
	}
}

func TestAgentPromptCountsConversationInInputLimit(t *testing.T) {
	messages := []Message{{Role: "You", Text: "earlier"}}
	_, history, err := buildAgentPrompt(TurnStart{Design: "/p.ble", Messages: messages})
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := buildAgentPrompt(TurnStart{Design: "/p.ble", Messages: messages})
	request := strings.Repeat("x", agent.Limit-len(toolspec.AgentInstructions)-2-len(history)-len(base))
	if _, _, err := buildAgentPrompt(TurnStart{Design: "/p.ble", Messages: messages, Request: request}); err != nil {
		t.Fatalf("exact input boundary: %v", err)
	}
	if _, _, err := buildAgentPrompt(TurnStart{Design: "/p.ble", Messages: messages, Request: request + "x"}); err == nil {
		t.Fatal("accepted oversized prompt")
	}
}
