package tools

import (
	"maquette/internal/agent"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"strings"
	"testing"
)

func TestPromptOmitsEmptyConversation(t *testing.T) {
	prompt, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, "go", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prompt, "Previous conversation") {
		t.Fatalf("empty history in prompt: %s", prompt[len(prompt)-120:])
	}
}

func TestPromptCarriesTheSelectionAndSkillItIsGiven(t *testing.T) {
	prompt, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, "go", "Selected: Hero\n", "Skill chosen by the user: Tidy\n")
	if err != nil || !strings.Contains(prompt, "Selected: Hero") || !strings.Contains(prompt, "Skill chosen by the user: Tidy") {
		t.Fatalf("selection or skill missing from prompt: %v", err)
	}
	bare, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, "go", "", "")
	if err != nil || strings.Contains(bare, "Selected: Hero") || strings.Contains(bare, "Skill chosen by the user: Tidy") {
		t.Fatalf("a request without them mentions them: %v", err)
	}
}

func TestAgentPromptNamesDesignProjectAndSystem(t *testing.T) {
	system := &mqt.DesignSystemContext{Title: "Romlin"}
	prompt, err := buildAgentPrompt("/work/app/.maquette/home.mqt", &projects.Project{Name: "App", Path: "/work/app"}, system, nil, []Message{{Role: "You", Text: "earlier"}}, "design a sign-in screen", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Current design: /work/app/.maquette/home.mqt", "Project: App (/work/app)", `Design system: "Romlin"`, "earlier", "design a sign-in screen"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, `"children"`) {
		t.Error("prompt carries document JSON instead of leaving it to the tools")
	}
}

func TestAgentPromptCountsConversationInInputLimit(t *testing.T) {
	base, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := strings.Repeat("x", agent.Limit-len(base))
	if exact, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, request, "", ""); err != nil || len(exact) != agent.Limit {
		t.Fatalf("exact input boundary: %d, %v", len(exact), err)
	}
	if _, err := buildAgentPrompt("/p.mqt", nil, nil, nil, nil, request+"x", "", ""); err == nil {
		t.Fatal("accepted oversized prompt")
	}
}
