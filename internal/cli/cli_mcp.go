package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/tools"
	"os"
	"path/filepath"
)

const mcpServerName = "maquette"

// cliMCP runs `maquette-cli mcp`, the stdio MCP server, or `maquette-cli mcp
// install [--project dir]`, which registers it in the project's .mcp.json.
func cliMCP(args []string) int {
	if len(args) == 0 {
		if err := tools.ServeMCP(); err != nil {
			fmt.Fprintln(os.Stderr, "mcp:", err)
			return 1
		}
		return 0
	}
	if args[0] != "install" {
		fmt.Fprintf(os.Stderr, "mcp: unknown subcommand %q\n", args[0])
		return 2
	}
	path := filepath.Join(flagVal(args[1:], "--project", "."), ".mcp.json")
	added, err := installMCPServer(path)
	if err != nil {
		errreport.Capture(err)
		fmt.Fprintln(os.Stderr, "mcp install:", err)
		return 1
	}
	if added {
		fmt.Printf("added %q to %s\n", mcpServerName, path)
	} else {
		fmt.Printf("%q is already in %s\n", mcpServerName, path)
	}
	return 0
}

// installMCPServer adds the maquette server to the .mcp.json at path, creating
// the file when it is missing, and leaves everything else in it as it is. It
// reports whether it changed the file.
func installMCPServer(path string) (bool, error) {
	config := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false, err
	default:
		if err := json.Unmarshal(data, &config); err != nil {
			return false, fmt.Errorf("%s: %w", path, err)
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := config["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return false, fmt.Errorf("%s: mcpServers: %w", path, err)
		}
	}
	if _, ok := servers[mcpServerName]; ok {
		return false, nil
	}
	servers[mcpServerName] = json.RawMessage(`{"command":"maquette-cli","args":["mcp"]}`)
	if config["mcpServers"], err = json.Marshal(servers); err != nil {
		return false, err
	}
	out, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return false, err
	}
	return true, os.WriteFile(path, append(out, '\n'), 0o644)
}
