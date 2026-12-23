// Package agentchat is the model of a conversation with a local agent: its
// messages and steps, how a running turn folds the provider's events, the
// permission questions it waits on, and how conversations are kept on disk.
// It has no UI; the editor draws it and the CLI prints it.
package agentchat

import (
	"blueline/internal/agent"
	"blueline/internal/toolhost"
	"strings"
	"time"
)

// The roles of a conversation's messages, as stored and as given to the agent.
const (
	RolePerson = "You"
	RoleAgent  = "Agent"
)

// Conversation is one conversation with the agent. Only its exported, tagged
// fields are saved.
type Conversation struct {
	ID       string    `json:"-"`
	Dir      string    `json:"-"` // where it is saved; empty when it is not kept
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	Messages []Message `json:"messages"`
	// Session is the provider's session for the conversation, kept so that the
	// next turn continues it rather than starting over; SessionProvider is the
	// provider it belongs to.
	Session         string `json:"session,omitempty"`
	SessionProvider string `json:"provider,omitempty"`
}

// Message is a request from the person or the agent's reply to it.
type Message struct {
	Role  string `json:"role"`
	Text  string `json:"text"`
	Steps []Step `json:"steps,omitempty"` // what the agent said and did before its closing message
	// Changed holds the designs the turn changed. Only the latest turn keeps it.
	Changed []toolhost.Change `json:"-"`
	Took    time.Duration     `json:"took,omitempty"` // how long the agent worked on the turn; zero when unknown
	At      time.Time         `json:"at,omitzero"`    // when the message was sent; zero in older saved conversations
	Usage   agent.Usage       `json:"usage,omitzero"` // tokens and cost of the turn
	Ended   End               `json:"ended,omitempty"`
	Error   string            `json:"error,omitempty"` // why a failed turn stopped
	Open    bool              `json:"-"`               // the turn's steps are shown
	Copied  time.Time         `json:"-"`               // when the message was last copied
}

// Folded reports whether the turn's steps are collapsed to its "Worked for"
// line. A turn that was stopped or failed stays itemised.
func (m *Message) Folded() bool { return !m.Open && m.Ended == "" }

// End is how a turn that did not finish ended.
type End string

// How a turn ended early.
const (
	Stopped End = "stopped" // the person stopped it
	Failed  End = "failed"
)

// PermissionTrace records a permission request the person answered.
type PermissionTrace struct {
	Title    string         `json:"title"`
	Detail   string         `json:"detail,omitempty"`
	Parent   string         `json:"parent,omitempty"` // ID of the sub-agent call that asked
	Decision agent.Decision `json:"decision"`
	Took     time.Duration  `json:"took,omitempty"` // how long the request waited
}

// Step is one thing the agent did during a turn: say something (text), think
// (a thought), call a tool, update its plan, report a notice or have a
// permission request answered.
type Step struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"` // Text is the agent's reasoning
	// A thought is timed from the agent's previous activity until its next; a
	// call from when it was first reported until it finished. Started is
	// absent in older saved conversations.
	Started    time.Time         `json:"started,omitzero"`
	Took       time.Duration     `json:"took,omitempty"`
	Call       *agent.Call       `json:"call,omitempty"`
	Plan       []agent.PlanEntry `json:"plan,omitempty"`
	Notice     *agent.Notice     `json:"notice,omitempty"`
	Permission *PermissionTrace  `json:"permission,omitempty"`

	Thinking bool `json:"-"` // the thought is still arriving
	Asking   bool `json:"-"` // the call waits for the person to allow it
	Toggled  bool `json:"-"` // the person flipped whether the step's details show
	// GroupOpen and GroupClosed are set on the first step of a work group the
	// person opened or closed, overriding how the group starts.
	GroupOpen, GroupClosed bool `json:"-"`
}

// Meta reports whether the step is a plan, notice or permission record rather
// than text or a call.
func (s Step) Meta() bool { return s.Plan != nil || s.Notice != nil || s.Permission != nil }

// Said reports whether the step is a message to the person.
func (s Step) Said() bool { return s.Call == nil && !s.Thought && !s.Meta() }

// SessionFor is the provider session to continue, if it is the provider's own.
func (c *Conversation) SessionFor(provider string) string {
	if c.SessionProvider != provider {
		return ""
	}
	return c.Session
}

// PromptMessages is the transcript as the agent's prompt carries it.
func (c *Conversation) PromptMessages() []toolhost.Message {
	messages := make([]toolhost.Message, len(c.Messages))
	for i, m := range c.Messages {
		messages[i] = toolhost.Message{Role: m.Role, Text: m.Text}
	}
	return messages
}

// Title is the start of the person's first request, or "New conversation".
func (c *Conversation) Title() string {
	for _, message := range c.Messages {
		if message.Role != RolePerson {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(message.Text), "\n")
		title := strings.Join(strings.Fields(first), " ")
		if runes := []rune(title); len(runes) > 40 {
			title = strings.TrimSpace(string(runes[:40])) + "…"
		}
		if title != "" {
			return title
		}
	}
	return "New conversation"
}

// TotalUsage is the conversation's token use and cost, counting the running
// turn's live usage. Context figures are the latest reported.
func (c *Conversation) TotalUsage(live agent.Usage) agent.Usage {
	var total agent.Usage
	add := func(u agent.Usage) {
		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		total.Cost += u.Cost
		if u.Currency != "" {
			total.Currency = u.Currency
		}
		if u.ContextUsed != 0 {
			total.ContextUsed = u.ContextUsed
		}
		if u.ContextSize != 0 {
			total.ContextSize = u.ContextSize
		}
	}
	for _, m := range c.Messages {
		add(m.Usage)
	}
	add(live)
	return total
}
