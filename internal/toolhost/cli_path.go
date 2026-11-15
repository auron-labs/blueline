package toolhost

// cli_path.go finds the blueline-cli binary an agent launches as its MCP
// server (`blueline-cli mcp`).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// CLIEnv names the variable that overrides the lookup, for tests and `go run`.
const CLIEnv = "BLUELINE_CLI"

// CLIName is the file name of the command line tool.
const CLIName = "blueline-cli"

// cliFile is the file name of the command line tool on this platform. Windows
// will not start a program whose file name lacks .exe, so an agent could not
// launch a bare blueline-cli there.
var cliFile = func() string {
	if runtime.GOOS == "windows" {
		return CLIName + ".exe"
	}
	return CLIName
}()

var errCLINotFound = errors.New("blueline-cli was not found. Reinstall Blueline, or run `mise run build`.") //nolint:revive,staticcheck // shown as is to the person

var (
	resourceMu  sync.Mutex
	resourceDir string
)

// SetResourceDir sets the app's resource directory, where a packaged app
// ships blueline-cli. The app runtime owns that path, so the editor passes it
// in; a headless run has none.
func SetResourceDir(dir string) {
	resourceMu.Lock()
	defer resourceMu.Unlock()
	resourceDir = dir
}

// CLIPath returns the absolute path of the blueline-cli that goes with the
// running program. The first match wins: BLUELINE_CLI, the running executable
// when it is blueline-cli, blueline-cli in the resource directory, then
// blueline-cli beside the running executable. PATH is never consulted, so a
// turn cannot pick up a stale installed copy.
func CLIPath() (string, error) {
	if override := os.Getenv(CLIEnv); override != "" {
		return absCLIPath(override)
	}
	exe, err := os.Executable()
	if err == nil && isCLIName(exe) {
		return absCLIPath(exe)
	}
	resourceMu.Lock()
	resources := resourceDir
	resourceMu.Unlock()
	candidates := []string{}
	if resources != "" {
		candidates = append(candidates, filepath.Join(resources, cliFile))
	}
	if err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), cliFile))
	}
	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return absCLIPath(candidate)
		}
	}
	return "", errCLINotFound
}

func absCLIPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("locate %s: %w", CLIName, err)
	}
	return abs, nil
}

func isCLIName(path string) bool {
	return strings.TrimSuffix(filepath.Base(path), ".exe") == CLIName
}
