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
	prompt, history, err := buildAgentPrompt("/p.ble", nil, nil, nil, nil, "go", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if history != "" || strings.Contains(prompt, "Previous conversation") {
		t.Fatalf("empty history in prompt: %q %q", history, prompt)
	}
}

func TestPromptCarriesTheSelectionAndSkillItIsGiven(t *testing.T) {
	prompt, _, err := buildAgentPrompt("/p.ble", nil, nil, nil, nil, "go", "Selected: Hero\n", "Skill chosen by the user: Tidy\n")
	if err != nil || !strings.Contains(prompt, "Selected: Hero") || !strings.Contains(prompt, "Skill chosen by the user: Tidy") {
		t.Fatalf("selection or skill missing from prompt: %v", err)
	}
	bare, _, err := buildAgentPrompt("/p.ble", nil, nil, nil, nil, "go", "", "")
	if err != nil || strings.Contains(bare, "Selected: Hero") || strings.Contains(bare, "Skill chosen by the user: Tidy") {
		t.Fatalf("a request without them mentions them: %v", err)
	}
}

func TestAgentPromptNamesDesignProjectAndSystem(t *testing.T) {
	system := &ble.DesignSystemContext{Title: "Romlin"}
	prompt, history, err := buildAgentPrompt("/work/app/.blueline/home.ble", &projects.Project{Name: "App", Path: "/work/app"}, system, nil, []Message{{Role: "You", Text: "earlier"}}, "design a sign-in screen", "", "")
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
	_, history, err := buildAgentPrompt("/p.ble", nil, nil, nil, messages, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := buildAgentPrompt("/p.ble", nil, nil, nil, messages, "", "", "")
	request := strings.Repeat("x", agent.Limit-len(toolspec.AgentInstructions)-2-len(history)-len(base))
	if _, _, err := buildAgentPrompt("/p.ble", nil, nil, nil, messages, request, "", ""); err != nil {
		t.Fatalf("exact input boundary: %v", err)
	}
	if _, _, err := buildAgentPrompt("/p.ble", nil, nil, nil, messages, request+"x", "", ""); err == nil {
		t.Fatal("accepted oversized prompt")
	}
}
