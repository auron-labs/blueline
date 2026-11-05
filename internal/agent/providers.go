package agent

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/auron-labs/harness-detect/packages/golang/harnessdetect"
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
			codex = &Provider{Name: "Codex · " + agentModel, executable: *harness.ExecutablePath, codex: true}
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

// Run sends one request using this provider's protocol and launch settings.
func (p Provider) Run(ctx context.Context, prompt, attachment string) (Reply, error) {
	if p.codex {
		return runAgent(ctx, p.executable, prompt, attachment)
	}
	return runACPAgent(ctx, p, prompt, attachment)
}
