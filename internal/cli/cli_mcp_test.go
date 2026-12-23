package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readServers(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	return config.Servers
}

func TestMCPInstallCreatesTheFile(t *testing.T) {
	dir := t.TempDir()
	out, _, code := runCLI(t, "", "mcp", "install", "--project", dir)
	if code != 0 || !strings.Contains(out, "added") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	server := readServers(t, filepath.Join(dir, ".mcp.json"))["blueline"]
	if server["command"] != "blueline-cli" || len(server["args"].([]any)) != 1 || server["args"].([]any)[0] != "mcp" {
		t.Fatalf("server = %v", server)
	}
}

func TestMCPInstallKeepsOtherServersAndOtherKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".mcp.json")
	existing := `{"mcpServers":{"other":{"command":"other","args":["--x"]}},"extra":{"a":1}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, code := runCLI(t, "", "mcp", "install", "--project", dir); code != 0 {
		t.Fatalf("code=%d", code)
	}
	servers := readServers(t, path)
	if servers["other"]["command"] != "other" || servers["blueline"] == nil {
		t.Fatalf("servers = %v", servers)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"extra"`) {
		t.Fatalf("dropped a top-level key: %s", data)
	}
}

func TestMCPInstallLeavesAnExistingEntryAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".mcp.json")
	existing := `{"mcpServers":{"blueline":{"command":"/custom/blueline-cli","args":["mcp"]}}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, code := runCLI(t, "", "mcp", "install", "--project", dir)
	if code != 0 || !strings.Contains(out, "already") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if data, _ := os.ReadFile(path); string(data) != existing {
		t.Fatalf("rewrote the file: %s", data)
	}
}

func TestMCPInstallRefusesInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".mcp.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers": `), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, "", "mcp", "install", "--project", dir)
	if code != 1 || !strings.Contains(errOut, ".mcp.json") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	if data, _ := os.ReadFile(path); string(data) != `{"mcpServers": ` {
		t.Fatalf("modified an unparseable file: %s", data)
	}
}

func TestMCPInstallWritesToTheRepositoryRoot(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if _, _, code := runCLI(t, "", "mcp", "install"); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if readServers(t, filepath.Join(root, ".mcp.json"))["blueline"] == nil {
		t.Fatal("no blueline server at the repository root")
	}
	if _, err := os.Stat(filepath.Join(sub, ".mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("wrote .mcp.json in the current directory: %v", err)
	}
}

func TestMCPUnknownSubcommand(t *testing.T) {
	if _, _, code := runCLI(t, "", "mcp", "bogus"); code != 2 {
		t.Fatalf("code=%d", code)
	}
}
