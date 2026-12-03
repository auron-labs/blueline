package agent

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Status is the state of one tool call.
type Status string

const (
	// ToolRunning marks a call the agent is still executing.
	ToolRunning Status = "running"
	// ToolDone marks a call that finished.
	ToolDone Status = "done"
	// ToolFailed marks a call that errored.
	ToolFailed Status = "failed"
)

// Call is the latest known state of one tool call. Consumers merge updates
// that share an ID; a field a provider has not reported yet is empty.
type Call struct {
	ID          string `json:"id"`
	Name        string `json:"name"`        // the provider's tool name
	Description string `json:"description"` // the `description` argument the agent gave the call
	Detail      string `json:"detail"`      // the file or argument the call acts on
	Status      Status `json:"status"`
	Error       string `json:"error"`    // why a failed call failed
	Subagent    bool   `json:"subagent"` // the call starts a sub-agent
	Parent      string `json:"parent"`   // ID of the sub-agent call this call was made inside
	Prompt      string `json:"prompt"`   // the brief a sub-agent was given
}

// Label is the call's display text: its description, or a readable tool name.
func (c Call) Label() string {
	if c.Description != "" {
		return c.Description
	}
	return readableTool(c.Name)
}

// Tool is the call's tool name without Blueline's MCP server prefix.
func (c Call) Tool() string {
	return strings.TrimPrefix(c.Name, "mcp__"+toolServerName+"__")
}

// Merge folds update into c and returns it.
func (c Call) Merge(update Call) *Call {
	if update.Name != "" {
		c.Name = update.Name
	}
	if update.Description != "" {
		c.Description = update.Description
	}
	if update.Detail != "" {
		c.Detail = update.Detail
	}
	if update.Status != "" {
		c.Status = update.Status
	}
	if update.Error != "" {
		c.Error = update.Error
	}
	if update.Prompt != "" {
		c.Prompt = update.Prompt
	}
	c.Subagent = c.Subagent || update.Subagent
	if update.Parent != "" {
		c.Parent = update.Parent
	}
	return &c
}

// isSubagentTool reports whether a Claude Code tool name starts a sub-agent:
// "Task", or "Agent" in newer versions.
func isSubagentTool(name string) bool { return name == "Task" || name == "Agent" }

// Event reports agent activity during a turn, in order, whichever provider
// protocol produced it.
type Event struct {
	Text       string // agent message text to append to the message in progress
	NewMessage bool   // Text starts a new message rather than continuing one
	Thought    bool   // Text is the agent's reasoning rather than a message to the person
	Call       *Call
}

const errorLimit = 4000

// readableTool turns "mcp__blueline__get_app_state" or "get_app_state" into "Get app state".
func readableTool(name string) string {
	name = strings.TrimSpace(Call{Name: name}.Tool())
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

// describeArguments reads what a call's arguments say about it: the
// `description` the agent gave it and the file or argument it acts on.
func describeArguments(args map[string]any) (description, detail string) {
	description, _ = args["description"].(string)
	for _, key := range []string{"filePath", "file_path", "path", "notebook_path", "pattern", "query", "url", "command"} {
		value, _ := args[key].(string)
		value, _, _ = strings.Cut(strings.TrimSpace(value), "\n")
		if value == "" {
			continue
		}
		if strings.HasSuffix(strings.ToLower(key), "path") {
			value = filepath.Base(value)
		}
		detail = value
		break
	}
	return strings.TrimSpace(description), detail
}
