package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/harness-detect/packages/golang/harnessdetect"
	acp "github.com/caelis-labs/acp-go-sdk"
)

type Provider struct {
	Name       string
	executable string
	args       []string
	codex      bool
}

func DetectProviders() ([]Provider, error) {
	found, err := harnessdetect.DetectInstalledHarnesses(harnessdetect.CheckOptions{})
	if err != nil {
		return nil, fmt.Errorf("detect local agents: %w", err)
	}
	var providers []Provider
	var codex *Provider
	// shortcut: harness-detect has no ACP launch metadata; move these recipes upstream when it does.
	commands := map[string][]string{
		"gemini-cli":    {"--acp"},
		"opencode":      {"acp"},
		"kimi-code-cli": {"acp"},
		"kiro-cli":      {"acp"},
	}
	for _, harness := range found {
		// Config directories alone do not establish that a harness is runnable.
		if harness.ExecutablePath == nil || !filepath.IsAbs(*harness.ExecutablePath) {
			continue
		}
		if harness.Key == "codex" {
			codex = &Provider{Name: "Codex · CLI", executable: *harness.ExecutablePath, codex: true}
		}
		if args, ok := commands[harness.Key]; ok {
			providers = append(providers, Provider{Name: harness.Name + " · ACP", executable: *harness.ExecutablePath, args: args})
		}
	}
	// Adapters can bundle the harness and are not yet in harness-detect's registry.
	for _, adapter := range []struct{ name, executable string }{
		{"Codex · ACP", "codex-acp"},
		{"Claude Code · ACP", "claude-agent-acp"},
	} {
		path, err := exec.LookPath(adapter.executable)
		if err == nil && filepath.IsAbs(path) {
			providers = append(providers, Provider{Name: adapter.name, executable: path})
		}
	}
	if codex != nil {
		providers = append([]Provider{*codex}, providers...)
	}
	return providers, nil
}

// toolServerName is how agents see Penpoc's MCP server; ACP agents prefix tool
// names with it, which permission requests are matched on.
const toolServerName = "penpoc"

// ToolServer is the stdio MCP server an agent launches to reach Penpoc's tools.
type ToolServer struct {
	Command string
	Args    []string
	Env     map[string]string
}

// Request is one agent turn.
type Request struct {
	Prompt     string
	Attachment string // optional reference image path
	Dir        string // working directory: the project folder
	Tools      ToolServer
	Model      string      // model ID from Options; empty uses the provider's own choice
	Effort     string      // reasoning effort ID from Options; empty uses the model's default
	OnEvent    func(Event) // optional; receives activity as it happens, from the goroutine running the turn
	Permit     Permit      // optional; asks the user before ACP agents act beyond Penpoc's tools. Without it they are refused.
}

// Run sends one request using this provider's protocol and launch settings and
// returns the agent's closing message. The agent edits designs through the
// tool server, so there is no document to return.
func (p Provider) Run(ctx context.Context, req Request) (string, error) {
	if p.codex {
		return runAgent(ctx, p.executable, req)
	}
	return runACPAgent(ctx, p, req)
}

// codexConfig renders the server as per-invocation `-c` overrides. Codex
// refuses tools annotated as destructive, such as execute, under its
// non-interactive "never" approval policy unless the server's tools are
// approved, so Penpoc's own tools are approved here and nothing else is. The
// tool timeout is long because delete_design waits for the user's decision.
func (s ToolServer) codexConfig(name string) []string {
	quote := func(v any) string {
		b, _ := json.Marshal(v) // JSON strings and arrays are valid TOML values
		return string(b)
	}
	prefix := "mcp_servers." + name + "."
	args := []string{"-c", prefix + "command=" + quote(s.Command), "-c", prefix + "args=" + quote(append([]string{}, s.Args...)), "-c", prefix + "default_tools_approval_mode=\"approve\"", "-c", prefix + "tool_timeout_sec=3600"}
	if len(s.Env) > 0 {
		pairs := make([]string, 0, len(s.Env))
		for _, key := range slices.Sorted(maps.Keys(s.Env)) {
			pairs = append(pairs, quote(key)+"="+quote(s.Env[key]))
		}
		args = append(args, "-c", prefix+"env={"+strings.Join(pairs, ",")+"}")
	}
	return args
}

// acpServer renders the server for ACP session/new.
func (s ToolServer) acpServer(name string) acp.McpServer {
	env := []acp.EnvVariable{}
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		env = append(env, acp.EnvVariable{Name: key, Value: s.Env[key]})
	}
	return acp.McpServer{Stdio: &acp.McpServerStdio{Name: name, Command: s.Command, Args: append([]string{}, s.Args...), Env: env}}
}
