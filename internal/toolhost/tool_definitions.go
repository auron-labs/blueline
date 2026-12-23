package toolhost

import (
	"blueline/internal/toolspec"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolDefinitions lists the MCP definitions of the tools offered to an agent,
// in the tool table's order. The tracking tools are included only when
// tracking is on, and the browser only when the tools run in the app.
func ToolDefinitions(tracking, headless bool) ([]*mcp.Tool, error) {
	var offered []*mcp.Tool
	for _, name := range offeredToolNames(tracking, headless) {
		spec, ok := toolspec.Lookup(name)
		if !ok {
			return nil, fmt.Errorf("bundled tool definitions: no definition for %s", name)
		}
		var definition mcp.Tool
		if err := json.Unmarshal(spec.Definition, &definition); err != nil {
			return nil, fmt.Errorf("bundled tool definitions: %s: %w", name, err)
		}
		offered = append(offered, &definition)
	}
	return offered, nil
}
