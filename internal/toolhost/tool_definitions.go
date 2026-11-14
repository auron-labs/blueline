package toolhost

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed mcp_tools.json
var mcpToolsJSON []byte

func toolDefinitions() (map[string]*mcp.Tool, error) {
	var listed []*mcp.Tool
	if err := json.Unmarshal(mcpToolsJSON, &listed); err != nil {
		return nil, fmt.Errorf("bundled tool definitions: %w", err)
	}
	definitions := make(map[string]*mcp.Tool, len(listed))
	for _, t := range listed {
		definitions[t.Name] = t
	}
	return definitions, nil
}

// ToolDefinitions lists the MCP definitions of the tools offered to an agent,
// in the tool table's order. The tracking tools are included only when
// tracking is on, and the browser only when the tools run in the app.
func ToolDefinitions(tracking, headless bool) ([]*mcp.Tool, error) {
	definitions, err := toolDefinitions()
	if err != nil {
		return nil, err
	}
	var offered []*mcp.Tool
	for _, name := range offeredToolNames(tracking, headless) {
		definition, ok := definitions[name]
		if !ok {
			return nil, fmt.Errorf("bundled tool definitions: no definition for %s", name)
		}
		offered = append(offered, definition)
	}
	return offered, nil
}

// TakesFilePath reports whether the named tool's input has a filePath.
func TakesFilePath(name string) bool { return filePathTools()[name] }

var filePathTools = sync.OnceValue(func() map[string]bool {
	var listed []struct {
		Name        string `json:"name"`
		InputSchema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal(mcpToolsJSON, &listed); err != nil {
		return nil
	}
	tools := map[string]bool{}
	for _, t := range listed {
		if _, ok := t.InputSchema.Properties["filePath"]; ok {
			tools[t.Name] = true
		}
	}
	return tools
})
