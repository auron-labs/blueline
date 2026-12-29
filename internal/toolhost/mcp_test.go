package toolhost

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectMCP serves the host's tools over in-memory pipes to a real MCP
// client, as an agent's MCP server does, and returns the client's session.
func connectMCP(t *testing.T, h *Host) *mcp.ClientSession {
	t.Helper()
	definitions, err := ToolDefinitions(true, false)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "blueline", Version: "0"}, nil)
	for _, definition := range definitions {
		server.AddTool(definition, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result, err := h.Serve(os.Getenv(AgentTurnEnv), "", "", req.Params.Name, req.Params.Arguments)
			if err != nil {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil //nolint:nilerr // a failed tool call is a tool error result, not a protocol error
			}
			var image ImageResult
			if json.Unmarshal(result, &image) == nil && image.Type == "image" {
				content := []mcp.Content{&mcp.ImageContent{Data: image.Data, MIMEType: image.MimeType}}
				if info, err := json.Marshal(image.Info); err == nil && len(image.Info) > 0 {
					content = append(content, &mcp.TextContent{Text: string(info)})
				}
				return &mcp.CallToolResult{Content: content}, nil
			}
			text := string(result)
			_ = json.Unmarshal(result, &text) // a string result is plain text; anything else stays its JSON
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Error(err)
		}
	})
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("want one content block, got %d", len(res.Content))
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
