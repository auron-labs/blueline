// Package toolspec names Blueline's tool server and describes its tools: the
// names agents and MCP clients see them under, each tool's definition from
// mcp_tools.json, and the instructions agents get with them. It imports
// nothing from Blueline, so the agent runners, the tool host, the MCP server,
// the CLI and the Agent panel all read the same names from it.
package toolspec

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

const (
	// ServerName is the MCP server name agents and MCP clients see
	// Blueline's tools under.
	ServerName = "blueline"
	// CLIName is the file name of the command line tool, which also serves
	// the tools over MCP (`blueline-cli mcp`).
	CLIName = "blueline-cli"
	// ImportPage is the tool the browser extension's API calls to import a
	// page captured in the user's own browser. It is not offered to agents,
	// so mcp_tools.json does not define it.
	ImportPage = "import_page"
)

// QualifiedName is the name an agent calls an MCP server's tool by:
// mcp__<server>__<tool>.
func QualifiedName(server, tool string) string { return "mcp__" + server + "__" + tool }

// SplitQualifiedName is the server and tool of a name QualifiedName makes.
func SplitQualifiedName(name string) (server, tool string, ok bool) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return "", "", false
	}
	server, tool, ok = strings.Cut(rest, "__")
	return server, tool, ok && server != "" && tool != ""
}

//go:embed mcp_tools.json
var toolsJSON []byte

// Tool is one tool's definition.
type Tool struct {
	Name string
	// ReadOnly is the definition's readOnlyHint: the tool changes nothing.
	ReadOnly bool
	// TakesFilePath reports whether the tool's input has a filePath, which
	// names the design it works on.
	TakesFilePath bool
	// Definition is the tool's whole MCP definition, as JSON.
	Definition json.RawMessage
	// InputSchema is the JSON Schema of the tool's input.
	InputSchema json.RawMessage
}

// Tools lists the definitions of the tools agents are offered, in
// mcp_tools.json's order.
var Tools = sync.OnceValue(func() []Tool {
	var listed []json.RawMessage
	if err := json.Unmarshal(toolsJSON, &listed); err != nil {
		panic("toolspec: mcp_tools.json: " + err.Error())
	}
	tools := make([]Tool, len(listed))
	for i, raw := range listed {
		var t struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Annotations struct {
				ReadOnly bool `json:"readOnlyHint"`
			} `json:"annotations"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			panic("toolspec: mcp_tools.json: " + err.Error())
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
			panic("toolspec: mcp_tools.json: " + t.Name + ": " + err.Error())
		}
		_, takesFilePath := schema.Properties["filePath"]
		tools[i] = Tool{Name: t.Name, ReadOnly: t.Annotations.ReadOnly, TakesFilePath: takesFilePath, Definition: raw, InputSchema: t.InputSchema}
	}
	return tools
})

// Lookup is the definition of the named tool among Tools, and false for a
// tool agents are not offered, such as ImportPage.
func Lookup(name string) (Tool, bool) {
	for _, t := range Tools() {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}
