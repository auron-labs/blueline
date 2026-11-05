package main

import (
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/auron-labs/harness-detect/packages/golang/harnessdetect"
)

type agentProvider struct {
	name, executable string
	args             []string
	codex            bool
}

func detectAgentProviders() ([]agentProvider, error) {
	found, err := harnessdetect.DetectInstalledHarnesses(harnessdetect.CheckOptions{})
	if err != nil {
		return nil, fmt.Errorf("detect local agents: %w", err)
	}
	var providers []agentProvider
	var codex *agentProvider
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
			codex = &agentProvider{name: "Codex · " + agentModel, executable: *harness.ExecutablePath, codex: true}
		}
		if args, ok := commands[harness.Key]; ok {
			providers = append(providers, agentProvider{name: harness.Name + " · ACP", executable: *harness.ExecutablePath, args: args})
		}
	}
	// Adapters can bundle the harness and are not yet in harness-detect's registry.
	for _, adapter := range []struct{ name, executable string }{
		{"Codex · ACP", "codex-acp"},
		{"Claude Code · ACP", "claude-agent-acp"},
	} {
		path, err := exec.LookPath(adapter.executable)
		if err == nil && filepath.IsAbs(path) {
			providers = append(providers, agentProvider{name: adapter.name, executable: path})
		}
	}
	if codex != nil {
		providers = append([]agentProvider{*codex}, providers...)
	}
	return providers, nil
}

func (p *agentPanel) selectedProvider() (agentProvider, bool) {
	for _, provider := range p.providers {
		if provider.name == p.provider {
			return provider, true
		}
	}
	return agentProvider{}, false
}

func (p *agentPanel) setProviders(providers []agentProvider, err error) {
	p.providers, p.discovering = providers, false
	p.discoveryNotice = ""
	if err != nil {
		p.discoveryNotice = err.Error()
	} else if len(providers) == 0 {
		p.discoveryNotice = "No supported local agents found. Install an ACP harness or adapter, sign in with its CLI, then refresh."
	}
	if _, ok := p.selectedProvider(); !ok {
		p.provider = ""
		if len(providers) > 0 {
			p.provider = providers[0].name
		}
	}
}

func (a *editorApp) refreshAgentProviders() {
	p, win := &a.agent, a.win
	if win == nil || p.closed || p.discovering || p.running {
		return
	}
	p.discovering = true
	go func() {
		providers, err := detectAgentProviders()
		win.Update(func() {
			if !p.closed {
				p.setProviders(providers, err)
			}
		})
	}()
}
