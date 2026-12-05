package agent

import (
	"blueline/internal/applog"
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
	// AllowAlways permits the rest of the turn.
	AllowAlways
)

// Permission describes what an agent wants to do.
type Permission struct {
	Title     string // what the agent wants to do, for example "Run a command"
	Kind      string // the tool kind: execute, edit, delete, ...
	Detail    string // the command or file path
	CanAlways bool   // an allow can be remembered for the rest of the turn
	Parent    string // ID of the sub-agent call that asks, if a sub-agent does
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
	permission := describePermission(req)
	decision, err := permit(ctx, permission) //nolint:contextcheck // the turn context governs; the ACP request ctx is not used here
	if err != nil {
		return cancelled, nil //nolint:nilerr // a failed prompt cancels the request without failing the turn
	}
	var response acp.RequestPermissionResponse
	var ok bool
	switch decision { //nolint:exhaustive // Deny and anything else decline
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
		if tool, ok := strings.CutPrefix(name, "mcp__"+toolServerName+"__"); ok && tool != "" {
			return tool
		}
		for _, separator := range []string{"__", "/", ":", "."} {
			if tool, ok := strings.CutPrefix(name, toolServerName+separator); ok && slices.Contains(served, tool) {
				return tool
			}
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
	p.Parent = claudeMeta(call.Meta).ParentToolUseID
	for _, option := range req.Options {
		if option.Kind == acp.PermissionOptionKindAllowAlways {
			p.CanAlways = true
		}
	}
	return p
}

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
