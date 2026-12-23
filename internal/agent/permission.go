package agent

import (
	"blueline/internal/applog"
	"blueline/internal/toolspec"
	"context"
	"log/slog"
	"slices"
	"strings"

	acp "github.com/caelis-labs/acp-go-sdk"
)

// Decision is how the user answered a permission request.
type Decision int

const (
	// Deny declines the request; the agent may report it and move on.
	Deny Decision = iota
	// AllowOnce permits this one action.
	AllowOnce
	// AllowTurn permits this action and the turn's later requests of the same
	// kind. Providers are only ever told to allow this one: Blueline remembers
	// the rest itself, so that nothing is remembered beyond the turn.
	AllowTurn
)

// Permission describes what an agent wants to do.
type Permission struct {
	Title  string // what the agent wants to do, for example "Run a command"
	Kind   string // the tool kind: execute, edit, delete, ...
	Detail string // the command or file path
	// ForTurn reports that Title names one kind of action, so an allow can
	// cover the turn's later requests with the same Kind and Title.
	ForTurn bool
	CallID  string // ID of the tool call that asks, when it comes from one
	Parent  string // ID of the sub-agent call that asks, if a sub-agent does
}

// Permit asks the user to decide on a permission request.
type Permit func(ctx context.Context, p Permission) (Decision, error)

// RequestPermission answers an agent's permission request. Blueline's own tools
// are allowed: the tool host asks the user before anything destructive. Every
// other action goes to the user, and is cancelled when there is no one to ask.
func (c *agentACPClient) RequestPermission(_ context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	slog.Debug("agent received", "permission", applog.JSON{V: req})
	selected := func(kinds ...acp.PermissionOptionKind) (acp.RequestPermissionResponse, bool) {
		for _, kind := range kinds {
			for _, option := range req.Options {
				if option.Kind == kind {
					return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(option.OptionId)}, true
				}
			}
		}
		return acp.RequestPermissionResponse{}, false
	}
	cancelled := acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}
	req.ToolCall = c.announcedCall(req.ToolCall)
	if bluelineToolName(req.ToolCall, c.servedTools()) != "" {
		if response, ok := selected(acp.PermissionOptionKindAllowOnce); ok {
			return response, nil
		}
	}
	ctx, permit := c.turn()
	if permit == nil {
		return cancelled, nil
	}
	decline := func() (acp.RequestPermissionResponse, error) {
		// Declining lets the agent carry on and report it; cancelling would end its turn.
		if response, ok := selected(acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
			return response, nil
		}
		return cancelled, nil
	}
	// Only a one-off allow is ever sent: the agent's session outlives the turn,
	// and so would anything it remembered. Without one there is nothing to ask.
	allow, ok := selected(acp.PermissionOptionKindAllowOnce)
	if !ok {
		slog.Warn("agent permission declined: no one-off allow offered", "permission", applog.JSON{V: req})
		return decline()
	}
	permission := describePermission(req)
	decision, err := permit(ctx, permission) //nolint:contextcheck // the turn context governs; the ACP request ctx is not used here
	if err != nil {
		return cancelled, nil //nolint:nilerr // a failed prompt cancels the request without failing the turn
	}
	if decision == AllowOnce || decision == AllowTurn {
		return allow, nil
	}
	return decline()
}

// bluelineToolName returns the Blueline tool a call names, or "" when it is not
// recognisably one. ACP does not standardise MCP tool names. Claude Code's
// `mcp__<server>__<tool>` form is trusted as is; other agents qualify the tool
// with the server in their own way (`blueline__execute`, `blueline/execute`),
// so those forms must also name a tool the server offers. A bare tool name is
// not enough: it cannot be told from a built-in of the same name. Titles are
// not trusted: adapters put shell commands there.
func bluelineToolName(call acp.ToolCallUpdate, served []string) string {
	names := []string{}
	if call.Name != nil {
		names = append(names, *call.Name)
	}
	names = append(names, claudeMeta(call.Meta).ToolName)
	for _, name := range names {
		if tool, ok := strings.CutPrefix(name, toolspec.QualifiedName(toolspec.ServerName, "")); ok && tool != "" {
			return tool
		}
		for _, separator := range []string{"__", "/", ":", "."} {
			if tool, ok := strings.CutPrefix(name, toolspec.ServerName+separator); ok && slices.Contains(served, tool) {
				return tool
			}
		}
	}
	return ""
}

// actionTitles name the kinds of action an allow can cover for a turn. The
// protocol's other kinds (think, switch_mode, other) say too little about what
// a later request of the same kind would do, so each is asked about.
var actionTitles = map[acp.ToolKind]string{
	acp.ToolKindExecute: "Run a command",
	acp.ToolKindEdit:    "Edit a file",
	acp.ToolKindDelete:  "Delete a file",
	acp.ToolKindMove:    "Move a file",
	acp.ToolKindRead:    "Read a file",
	acp.ToolKindSearch:  "Search files",
	acp.ToolKindFetch:   "Access the web",
}

func describePermission(req acp.RequestPermissionRequest) Permission {
	call := req.ToolCall
	p := Permission{Title: "Tool call", CallID: string(call.ToolCallId), Parent: claudeMeta(call.Meta).ParentToolUseID}
	switch {
	case call.Title != nil && strings.TrimSpace(*call.Title) != "":
		p.Title = strings.TrimSpace(*call.Title)
	case call.Name != nil:
		p.Title = readableTool(*call.Name)
	}
	p.Detail = permissionDetail(call)
	if call.Kind == nil {
		return p
	}
	p.Kind = string(*call.Kind)
	// Some agents report a shell command that looks like a read or a search as
	// one. It is shown under the agent's own title and asked about every time.
	title, known := actionTitles[*call.Kind]
	if !known || *call.Kind != acp.ToolKindExecute && runsCommand(call) {
		return p
	}
	// The kind's title replaces the agent's, which may be all that shows the
	// command, or where a file moves.
	switch {
	case p.Detail == "":
		p.Detail = p.Title
	case p.Title == "Tool call" || strings.Contains(p.Detail, p.Title):
	case *call.Kind == acp.ToolKindExecute && !runsCommand(call):
		p.Detail = p.Title + "\n" + p.Detail
	case *call.Kind == acp.ToolKindMove:
		p.Detail += "\n" + p.Title
	}
	p.Title, p.ForTurn = title, true
	return p
}

// runsCommand reports whether the call's arguments carry a command.
func runsCommand(call acp.ToolCallUpdate) bool {
	input, _ := call.RawInput.(map[string]any)
	return input["command"] != nil || input["cmd"] != nil
}

// permissionDetail is the command or the files the call acts on. It is never
// cut short: the person allows all of it.
func permissionDetail(call acp.ToolCallUpdate) string {
	if input, ok := call.RawInput.(map[string]any); ok {
		for _, key := range []string{"command", "cmd", "file_path", "filePath", "path", "url"} {
			switch value := input[key].(type) {
			case string:
				if strings.TrimSpace(value) != "" {
					return strings.TrimSpace(value)
				}
			case []any:
				parts := make([]string, 0, len(value))
				for _, part := range value {
					if s, ok := part.(string); ok {
						parts = append(parts, s)
					}
				}
				if len(parts) > 0 {
					return strings.TrimSpace(strings.Join(parts, " "))
				}
			}
		}
	}
	var paths []string
	add := func(path string) {
		if path != "" && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	for _, location := range call.Locations {
		add(location.Path)
	}
	for _, content := range call.Content {
		if content.Diff != nil {
			add(content.Diff.Path)
		}
	}
	return strings.Join(paths, "\n")
}
