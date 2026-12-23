package agentchat

import (
	"blueline/internal/agent"
	"testing"
)

func TestClosingMessage(t *testing.T) {
	say := func(text string) Step { return Step{Text: text} }
	call := Step{Call: &agent.Call{ID: "1"}}
	for _, tc := range []struct {
		name  string
		steps []Step
		want  string
		rest  int
	}{
		{"not streamed", nil, "summary", 0},
		{"only tools", []Step{call}, "summary", 1},
		{"ends with a message", []Step{say("first"), call, say("last ")}, "last", 2},
		{"ends on a tool call", []Step{say("first"), call}, "", 2},
		{"ends on a thought", []Step{say("first"), {Text: "hmm", Thought: true}}, "", 2},
		{"only thoughts", []Step{{Text: "hmm", Thought: true}}, "summary", 1},
	} {
		text, rest := closingMessage(tc.steps, "summary")
		if text != tc.want || len(rest) != tc.rest {
			t.Errorf("%s: text=%q rest=%d", tc.name, text, len(rest))
		}
	}
}
