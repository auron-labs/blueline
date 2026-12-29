package cli

import (
	"blueline/internal/atomicfile"
	"blueline/internal/cliexit"
	"blueline/internal/gitrepo"
	"blueline/internal/mcpserver"
	"blueline/internal/toolspec"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

func newMCPCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "mcp [--project dir]",
		Short: "Run a stdio MCP server for the running app or the project's files",
		Long: `Runs a stdio MCP server. Each call runs in the Blueline app when it is
running, and otherwise in a background process shared by all agents, which
starts when a call needs it (see 'daemon'). The project is the git
repository holding the current directory (the main worktree's folder for a
linked worktree) unless --project is given. Implementation tracking then
reads the code of the worktree it was started in. Outside a git repository
the client's user is asked for the folder.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := mcpserver.Serve(project); err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			return nil
		},
	}
	cmd.PersistentFlags().StringVar(&project, "project", "", "project folder (default: the git repository holding the current directory)")
	cmd.AddCommand(&cobra.Command{
		Use:   "install [--project dir]",
		Short: "Add the MCP server to the project's .mcp.json",
		Long: `Adds the MCP server to .mcp.json in the git repository holding the
current directory (the main worktree's folder for a linked worktree), or in
the current directory outside a repository, unless --project is given.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			dir := project
			if dir == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return cliexit.Fail("mcp install", err)
				}
				// .mcp.json configures the MCP client for the repository,
				// which need not hold a Blueline project.
				dir = cwd
				repo, inGit, err := gitrepo.Find(cwd)
				if err != nil {
					return cliexit.Fail("mcp install", err)
				}
				if inGit {
					dir = repo.Main
				}
			}
			path := filepath.Join(dir, ".mcp.json")
			added, err := installMCPServer(path)
			if err != nil {
				return cliexit.Fail("mcp install", err)
			}
			if added {
				fmt.Printf("added %q to %s\n", toolspec.ServerName, path)
			} else {
				fmt.Printf("%q is already in %s\n", toolspec.ServerName, path)
			}
			return nil
		},
	})
	return cmd
}

// installMCPServer adds the blueline server to the .mcp.json at path, creating
// the file when it is missing, and leaves everything else in it as it is. It
// reports whether it changed the file.
func installMCPServer(path string) (bool, error) {
	config := map[string]json.RawMessage{}
	data, err := os.ReadFile(path) //nolint:gosec // G304: reads the MCP config the command named
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false, fmt.Errorf("read mcp config: %w", err)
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
	if _, ok := servers[toolspec.ServerName]; ok {
		return false, nil
	}
	servers[toolspec.ServerName] = json.RawMessage(`{"command":"` + toolspec.CLIName + `","args":["mcp"]}`)
	if config["mcpServers"], err = json.Marshal(servers); err != nil {
		return false, fmt.Errorf("encode mcp servers: %w", err)
	}
	if err := atomicfile.WriteJSON(path, config, 0o644); err != nil {
		return false, fmt.Errorf("write mcp config: %w", err)
	}
	return true, nil
}
