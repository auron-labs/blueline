package agent

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type Status string

const (
	ToolRunning Status = "running"
	ToolDone    Status = "done"
	ToolFailed  Status = "failed"
)

// Call is the latest known state of one tool call. Consumers merge updates
// that share an ID; a field a provider has not reported yet is empty.
type Call struct {
	ID          string
	Name        string // the provider's tool name
	Description string // the `description` argument the agent gave the call
	Status      Status
	Error       string // why a failed call failed
}

func (c Call) Label() string {
	if c.Description != "" {
		return c.Description
	}
	return readableTool(c.Name)
}

func (c Call) Merge(update Call) *Call {
	if update.Name != "" {
		c.Name = update.Name
	}
	if update.Description != "" {
		c.Description = update.Description
	}
	if update.Status != "" {
		c.Status = update.Status
	}
	if update.Error != "" {
		c.Error = update.Error
	}
	return &c
}

// Event reports agent activity during a turn, in order, whichever provider
// protocol produced it.
type Event struct {
	Text       string // agent message text to append to the message in progress
	NewMessage bool   // Text starts a new message rather than continuing one
	Call       *Call
}

const errorLimit = 4000

// readableTool turns "mcp__maquette__get_app_state" or "get_app_state" into "Get app state".
func readableTool(name string) string {
	name = strings.TrimPrefix(name, "mcp__"+toolServerName+"__")
	name = strings.TrimSpace(name)
	if !strings.Contains(name, " ") {
		name = strings.ReplaceAll(name, "_", " ")
	}
	r, size := utf8.DecodeRuneInString(name)
	if size == 0 {
		return "Tool call"
	}
	return string(unicode.ToUpper(r)) + name[size:]
}

func clipError(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > errorLimit {
		text = strings.ToValidUTF8(text[:errorLimit], "") + "…"
	}
	return text
}
