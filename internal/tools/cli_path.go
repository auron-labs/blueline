package tools

// cli_path.go finds the maquette-cli binary an agent launches as its MCP
// server (`maquette-cli mcp`).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// cliEnv names the variable that overrides the lookup, for tests and `go run`.
const cliEnv = "MAQUETTE_CLI"

const cliName = "maquette-cli"

var errCLINotFound = errors.New("maquette-cli was not found. Reinstall Maquette, or run `mise run build`.")

var (
	resourceMu  sync.Mutex
	resourceDir string
)

// SetResourceDir sets the app's resource directory, where a packaged app
// ships maquette-cli. The app runtime owns that path, so the editor passes it
// in; a headless run has none.
func SetResourceDir(dir string) {
	resourceMu.Lock()
	defer resourceMu.Unlock()
	resourceDir = dir
}

// CLIPath returns the absolute path of the maquette-cli that goes with the
// running program. The first match wins: MAQUETTE_CLI, the running executable
// when it is maquette-cli, maquette-cli in the resource directory, then
// maquette-cli beside the running executable. PATH is never consulted, so a
// turn cannot pick up a stale installed copy.
func CLIPath() (string, error) {
	if override := os.Getenv(cliEnv); override != "" {
		return filepath.Abs(override)
	}
	exe, err := os.Executable()
	if err == nil && isCLIName(exe) {
		return filepath.Abs(exe)
	}
	resourceMu.Lock()
	resources := resourceDir
	resourceMu.Unlock()
	candidates := []string{}
	if resources != "" {
		candidates = append(candidates, filepath.Join(resources, cliName))
	}
	if err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), cliName))
	}
	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return filepath.Abs(candidate)
		}
	}
	return "", errCLINotFound
}

func isCLIName(path string) bool {
	return strings.TrimSuffix(filepath.Base(path), ".exe") == cliName
}
