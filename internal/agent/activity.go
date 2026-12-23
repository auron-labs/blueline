package agent

import (
	"blueline/internal/toolspec"
	"encoding/json"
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

// Kind classifies what a tool call does. Empty means other.
type Kind string

// Call kinds.
const (
	KindCommand Kind = "command"
	KindRead    Kind = "read"
	KindEdit    Kind = "edit" // file changes
	KindSearch  Kind = "search"
	KindWeb     Kind = "web"   // web search
	KindFetch   Kind = "fetch" // fetching a web page
	KindMCP     Kind = "mcp"   // another MCP server's tool
	KindSkill   Kind = "skill"
	KindDesign  Kind = "design" // Blueline's own MCP tools
)

// Call is the latest known state of one tool call. Consumers merge updates
// that share an ID; a field a provider has not reported yet is empty.
type Call struct {
	ID          string `json:"id"`
	Name        string `json:"name"`        // the provider's tool name
	Description string `json:"description"` // the `description` argument the agent gave the call
	Detail      string `json:"detail"`      // the file or argument the call acts on
	Status      Status `json:"status"`
	Error       string `json:"error"`                // why a failed call failed
	Subagent    bool   `json:"subagent"`             // the call starts a sub-agent
	Background  bool   `json:"background,omitempty"` // the call's work went on in the background
	Parent      string `json:"parent"`               // ID of the sub-agent call this call was made inside
	Prompt      string `json:"prompt"`               // the brief a sub-agent was given
	Kind        Kind   `json:"kind,omitempty"`
	Server      string `json:"server,omitempty"`   // MCP server name for KindMCP
	Input       string `json:"input,omitempty"`    // the call's arguments as indented JSON
	Output      string `json:"output,omitempty"`   // result text or command output
	ExitCode    *int   `json:"exitCode,omitempty"` // a command's exit code
	Diff        string `json:"diff,omitempty"`     // a file change as lines prefixed "+", "-" or " "
	Added       int    `json:"added,omitempty"`    // lines Diff adds
	Removed     int    `json:"removed,omitempty"`  // lines Diff removes
	Writes      bool   `json:"writes,omitempty"`   // the edit writes whole files rather than changing lines in them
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
	return strings.TrimPrefix(c.Name, toolspec.QualifiedName(toolspec.ServerName, ""))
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
	c.Background = c.Background || update.Background
	c.Writes = c.Writes || update.Writes
	if update.Parent != "" {
		c.Parent = update.Parent
	}
	if update.Kind != "" {
		c.Kind = update.Kind
	}
	if update.Server != "" {
		c.Server = update.Server
	}
	if update.Input != "" {
		c.Input = update.Input
	}
	if update.Output != "" {
		c.Output = update.Output
	}
	if update.ExitCode != nil {
		c.ExitCode = update.ExitCode
	}
	if update.Diff != "" {
		c.Diff, c.Added, c.Removed = update.Diff, update.Added, update.Removed
	}
	return &c
}

// classify maps a Claude Code tool name, as the Claude CLI and Claude's ACP
// adapter report it, to a Kind and, for another MCP server's tool, its server.
func classify(name string) (kind Kind, server string) {
	switch name {
	case "Bash":
		return KindCommand, ""
	case "Read", "NotebookRead":
		return KindRead, ""
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		return KindEdit, ""
	case "Grep", "Glob", "LS":
		return KindSearch, ""
	case "WebSearch":
		return KindWeb, ""
	case "WebFetch":
		return KindFetch, ""
	case "Skill":
		return KindSkill, ""
	}
	if server, _, ok := toolspec.SplitQualifiedName(name); ok {
		return mcpKind(server)
	}
	return "", ""
}

// writesWholeFile reports whether Claude Code's tool of that name writes a
// whole file, which is how it creates one.
func writesWholeFile(name string) bool { return name == "Write" }

// mcpKind is the Kind of a call to a tool of the MCP server named server and,
// for another server than Blueline's, that server.
func mcpKind(server string) (Kind, string) {
	if server == toolspec.ServerName {
		return KindDesign, ""
	}
	return KindMCP, server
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
	Plan       []PlanEntry // non-nil replaces the turn's plan; a non-nil empty slice clears it
	Notice     *Notice
	Usage      *Usage
}

// PlanStatus is the progress of one plan entry.
type PlanStatus string

// Plan entry statuses.
const (
	PlanPending PlanStatus = "pending"
	PlanActive  PlanStatus = "in_progress"
	PlanDone    PlanStatus = "completed"
)

// PlanEntry is one step of the agent's plan.
type PlanEntry struct {
	Content string     `json:"content"`
	Status  PlanStatus `json:"status"`
}

// NoticeKind says what a Notice reports.
type NoticeKind string

// Notice kinds.
const (
	NoticeCompacted NoticeKind = "compacted"
	NoticeRetry     NoticeKind = "retry"
	NoticeInfo      NoticeKind = "info"
	NoticeWarning   NoticeKind = "warning"
	NoticeError     NoticeKind = "error"
)

// Notice is a status line from the agent's runtime. Text is ready to show and
// may be empty for NoticeCompacted.
type Notice struct {
	Kind NoticeKind `json:"kind"`
	Text string     `json:"text"`
}

// Usage is token use and cost reported during a turn. Tokens and cost are for
// the current turn so far; ContextUsed and ContextSize are the latest snapshot
// of the conversation's context window. Zero means the provider did not report
// it, and an empty Currency means no cost was reported.
type Usage struct {
	InputTokens  int64   `json:"inputTokens,omitempty"`
	OutputTokens int64   `json:"outputTokens,omitempty"`
	ContextUsed  int64   `json:"contextUsed,omitempty"`
	ContextSize  int64   `json:"contextSize,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	Currency     string  `json:"currency,omitempty"`
}

// Merge returns u with every field update sets replacing it.
func (u Usage) Merge(update Usage) Usage {
	if update.InputTokens != 0 {
		u.InputTokens = update.InputTokens
	}
	if update.OutputTokens != 0 {
		u.OutputTokens = update.OutputTokens
	}
	if update.ContextUsed != 0 {
		u.ContextUsed = update.ContextUsed
	}
	if update.ContextSize != 0 {
		u.ContextSize = update.ContextSize
	}
	if update.Currency != "" {
		u.Cost, u.Currency = update.Cost, update.Currency
	}
	return u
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

// clip trims text and cuts it to errorLimit bytes.
func clip(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > errorLimit {
		text = strings.ToValidUTF8(text[:errorLimit], "") + "…"
	}
	return text
}

// lineDiff compares by trimming the common leading and trailing lines rather
// than a full LCS diff: providers give short edit snippets or whole files, and
// both are served well enough by that.
func lineDiff(oldText, newText string) (diff string, added, removed int) {
	oldLines, newLines := splitLines(oldText), splitLines(newText)
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	end := 0
	for end < len(oldLines)-start && end < len(newLines)-start &&
		oldLines[len(oldLines)-1-end] == newLines[len(newLines)-1-end] {
		end++
	}
	const context = 2
	out := make([]string, 0, len(oldLines)+len(newLines))
	for _, line := range oldLines[max(0, start-context):start] {
		out = append(out, " "+line)
	}
	for _, line := range oldLines[start : len(oldLines)-end] {
		out = append(out, "-"+line)
	}
	for _, line := range newLines[start : len(newLines)-end] {
		out = append(out, "+"+line)
	}
	for _, line := range oldLines[len(oldLines)-end : min(len(oldLines), len(oldLines)-end+context)] {
		out = append(out, " "+line)
	}
	removed = len(oldLines) - start - end
	added = len(newLines) - start - end
	if added == 0 && removed == 0 {
		return "", 0, 0
	}
	diff = strings.Join(out, "\n")
	if len(diff) > errorLimit { // clip would also trim a leading context line's space
		diff = clip(diff)
	}
	return diff, added, removed
}

// inputJSON formats a call's arguments for display; empty when there are none.
func inputJSON(args any) string {
	b, err := json.MarshalIndent(args, "", "  ")
	if err != nil || string(b) == "null" || string(b) == "{}" {
		return ""
	}
	return clip(string(b))
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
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
