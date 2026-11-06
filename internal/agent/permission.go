package agent

import (
	"context"
	"encoding/json"
	"strings"

	acp "github.com/caelis-labs/acp-go-sdk"
)

// Decision is the user's answer to a Permission.
type Decision int

const (
	Deny Decision = iota
	AllowOnce
	AllowAlways // the rest of the turn
)

// Permission describes an action that needs the user's decision.
type Permission struct {
	Title     string // what the agent wants to do, for example "Run a command"
	Kind      string // the tool kind: execute, edit, delete, ...
	Detail    string // the command or file path
	CanAlways bool   // an allow can be remembered for the rest of the turn
}

// Permit asks the user. It returns an error when the turn ends first.
type Permit func(ctx context.Context, p Permission) (Decision, error)

// RequestPermission answers an agent's permission request. Penpoc's own tools
// are allowed: the tool host asks the user before anything destructive. Every
// other action goes to the user, and is cancelled when there is no one to ask.
func (c *agentACPClient) RequestPermission(_ context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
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
	if penpocToolName(req.ToolCall) != "" {
		if response, ok := selected(acp.PermissionOptionKindAllowOnce); ok {
			return response, nil
		}
	}
	if c.permit == nil {
		return cancelled, nil
	}
	permission := describePermission(req)
	decision, err := c.permit(c.ctx, permission)
	if err != nil {
		return cancelled, nil
	}
	var response acp.RequestPermissionResponse
	ok := false
	switch decision {
	case AllowAlways:
		response, ok = selected(acp.PermissionOptionKindAllowAlways, acp.PermissionOptionKindAllowOnce)
	case AllowOnce:
		response, ok = selected(acp.PermissionOptionKindAllowOnce, acp.PermissionOptionKindAllowAlways)
	default:
		// Declining lets the agent carry on and report it; cancelling would end its turn.
		response, ok = selected(acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways)
	}
	if !ok {
		return cancelled, nil
	}
	return response, nil
}

// penpocToolName returns the Penpoc tool a call names, or "" when it is not
// recognisably one. ACP does not standardise MCP tool names; agents that
// report Claude Code's `mcp__<server>__<tool>` form are recognised, and any
// other form is asked about like any other action. Titles are not trusted:
// adapters put shell commands there.
func penpocToolName(call acp.ToolCallUpdate) string {
	prefix := "mcp__" + toolServerName + "__"
	names := []string{}
	if call.Name != nil {
		names = append(names, *call.Name)
	}
	var claude struct {
		ToolName string `json:"toolName"`
	}
	if json.Unmarshal(call.Meta["claudeCode"], &claude) == nil {
		names = append(names, claude.ToolName)
	}
	for _, name := range names {
		if tool, ok := strings.CutPrefix(name, prefix); ok && tool != "" {
			return tool
		}
	}
	return ""
}

func describePermission(req acp.RequestPermissionRequest) Permission {
	call := req.ToolCall
	p := Permission{Title: "Tool call"}
	switch {
	case call.Title != nil && strings.TrimSpace(*call.Title) != "":
		p.Title = strings.TrimSpace(*call.Title)
	case call.Name != nil:
		p.Title = readableTool(*call.Name)
	}
	if call.Kind != nil {
		p.Kind = string(*call.Kind)
	}
	p.Detail = permissionDetail(call)
	for _, option := range req.Options {
		if option.Kind == acp.PermissionOptionKindAllowAlways {
			p.CanAlways = true
		}
	}
	return p
}

// permissionDetail is the command or file path the request is about.
func permissionDetail(call acp.ToolCallUpdate) string {
	if input, ok := call.RawInput.(map[string]any); ok {
		for _, key := range []string{"command", "cmd", "file_path", "filePath", "path"} {
			switch value := input[key].(type) {
			case string:
				if strings.TrimSpace(value) != "" {
					return clipError(value)
				}
			case []any:
				parts := make([]string, 0, len(value))
				for _, part := range value {
					if s, ok := part.(string); ok {
						parts = append(parts, s)
					}
				}
				if len(parts) > 0 {
					return clipError(strings.Join(parts, " "))
				}
			}
		}
	}
	for _, location := range call.Locations {
		if location.Path != "" {
			return location.Path
		}
	}
	for _, content := range call.Content {
		if content.Diff != nil && content.Diff.Path != "" {
			return content.Diff.Path
		}
	}
	return ""
}
