package agent

import (
	"blueline/internal/gitrepo"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/harness-detect/packages/golang/harnessdetect"
	acp "github.com/caelis-labs/acp-go-sdk"
)

// Provider is an installed agent the app can start a session with.
type Provider struct {
	Name       string
	executable string
	args       []string
	codex      bool
	claude     bool
}

// DetectProviders finds the agent CLIs installed on this machine.
func DetectProviders() ([]Provider, error) {
	var providers []Provider
	codex, err := harnessdetect.CheckHarness("codex", harnessdetect.CheckOptions{})
	if err != nil {
		return nil, fmt.Errorf("detect local agents: %w", err)
	}
	// Config directories alone do not establish that Codex is runnable.
	if codex.ExecutablePath != nil && filepath.IsAbs(*codex.ExecutablePath) {
		providers = append(providers, Provider{Name: "Codex · CLI", executable: *codex.ExecutablePath, codex: true})
	}
	claude, err := harnessdetect.CheckHarness("claude", harnessdetect.CheckOptions{})
	if err != nil {
		return nil, fmt.Errorf("detect local agents: %w", err)
	}
	native := claude.ExecutablePath != nil && filepath.IsAbs(*claude.ExecutablePath)
	if native {
		providers = append(providers, Provider{Name: claudeProviderName, executable: *claude.ExecutablePath, claude: true})
	}
	launches, err := harnessdetect.DetectInstalledACPLaunches(harnessdetect.CheckOptions{})
	if err != nil {
		return nil, fmt.Errorf("detect local agents: %w", err)
	}
	for _, launch := range launches {
		// The CLI replaces Claude's ACP adapters.
		if native && isClaudeACP(launch.Name, launch.Command, launch.Args) {
			continue
		}
		providers = append(providers, Provider{Name: launch.Name, executable: launch.Command, args: launch.Args})
	}
	return providers, nil
}

func isClaudeACP(name, command string, args []string) bool {
	return strings.Contains(strings.ToLower(strings.Join(append([]string{name, filepath.Base(command)}, args...), " ")), "claude")
}

// CurrentProviderName is the name a saved provider choice goes by now: the
// Claude Code adapters it once named are replaced by the native provider.
func CurrentProviderName(name string, providers []Provider) string {
	if !slices.ContainsFunc(providers, func(p Provider) bool { return p.claude }) ||
		slices.ContainsFunc(providers, func(p Provider) bool { return p.Name == name }) {
		return name
	}
	if isClaudeACP(name, "", nil) {
		return claudeProviderName
	}
	return name
}

// toolServerName is how agents see Blueline's MCP server; ACP agents prefix tool
// names with it, which permission requests are matched on.
const toolServerName = "blueline"

// ToolServer is the stdio MCP server an agent launches to reach Blueline's tools:
// `blueline-cli mcp`.
type ToolServer struct {
	Command string
	Args    []string
	Env     map[string]string
	Tools   []string // names of the tools the server offers, which agents may call without asking
}

// Request is everything one agent turn needs.
type Request struct {
	Prompt string   // this turn's request and context
	Images []string // reference image paths (PNG or JPEG)
	Dir    string   // the project folder; agents run in its git root when it has one
	Tools  ToolServer
	// Instructions are given to the agent once per session: as its system
	// prompt where the agent supports that, else ahead of the first prompt.
	// History is the earlier conversation, sent only when the agent has no
	// memory of it. Both may be empty, leaving Prompt as the whole request.
	Instructions string
	History      string
	// Conversation keeps the agent's session alive between turns under this
	// key; see CloseSession. SessionID, when set, is the session of the
	// conversation's earlier turns, resumed when no live one exists. OnSession
	// reports the session in use so the caller can keep its ID.
	Conversation string
	SessionID    string
	OnSession    func(id string) `json:"-"`
	Model        string          // model ID from Options; empty uses the provider's own choice
	Effort       string          // reasoning effort ID from Options; empty uses the model's default
	OnEvent      func(Event)     `json:"-"` // optional; receives activity as it happens, from the goroutine running the turn
	Permit       Permit          `json:"-"` // optional; asks the user before ACP agents act beyond Blueline's tools. Without it they are refused.
}

// Run sends one request using this provider's protocol and launch settings and
// returns the agent's closing message. The agent edits designs through the
// tool server, so there is no document to return.
func (p Provider) Run(ctx context.Context, req Request) (string, error) {
	// An agent runs in the checkout holding the project, so it sees the same
	// files and guidance the repository's own tools do. A linked worktree is
	// its own checkout: its files are the ones being worked on.
	if req.Dir != "" {
		repo, ok, err := gitrepo.Find(req.Dir)
		if err != nil {
			slog.Warn("agent runs in the project folder: its git checkout was not found", "dir", req.Dir, "error", err)
		}
		if ok {
			req.Dir = repo.WorkTree
		}
	}
	if p.codex {
		return runAgent(ctx, p.executable, req)
	}
	if p.claude {
		return runClaudeAgent(ctx, p, req)
	}
	return runACPAgent(ctx, p, req)
}

// codexConfig renders the server as per-invocation `-c` overrides. Codex
// refuses tools annotated as destructive, such as delete_design, under its
// non-interactive "never" approval policy unless the server's tools are
// approved, so Blueline's own tools are approved here and nothing else is. The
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

func (s ToolServer) acpServer(name string) acp.McpServer {
	env := make([]acp.EnvVariable, 0, len(s.Env))
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		env = append(env, acp.EnvVariable{Name: key, Value: s.Env[key]})
	}
	return acp.McpServer{Stdio: &acp.McpServerStdio{Name: name, Command: s.Command, Args: append([]string{}, s.Args...), Env: env}}
}
