package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAgentDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixture uses Unix file permissions")
	}
	for _, tc := range []struct {
		name        string
		executables []string
		want        map[string][]string
	}{
		{"native", []string{"gemini", "opencode", "kimi", "kiro-cli", "codex"}, map[string][]string{
			"Gemini CLI · ACP": {"--acp"}, "OpenCode · ACP": {"acp"}, "Kimi Code CLI · ACP": {"acp"}, "Kiro CLI · ACP": {"acp"}, "Codex · " + agentModel: nil,
		}},
		{"adapter without base CLI", []string{"codex-acp", "claude-agent-acp"}, map[string][]string{"Codex · ACP": nil, "Claude Code · ACP": nil}},
		{"base CLI without adapter", []string{"claude"}, map[string][]string{}},
		{"config without executable", nil, map[string][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("PATH", bin)
			if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.executables {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			providers, err := detectAgentProviders()
			if err != nil {
				t.Fatal(err)
			}
			got := map[string][]string{}
			for _, provider := range providers {
				got[provider.name] = provider.args
				if filepath.Dir(provider.executable) != bin {
					t.Fatalf("unexpected executable %q", provider.executable)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("providers=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestAgentDiscoveryRejectsRelativePATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixture uses Unix file permissions")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	for _, name := range []string{"gemini", "codex-acp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	providers, err := detectAgentProviders()
	if err != nil || len(providers) != 0 {
		t.Fatalf("relative executables were offered: %v, %v", providers, err)
	}
}

func TestAgentProviderSelection(t *testing.T) {
	a := &editorApp{sess: newSession(NewDocument())}
	providers := []agentProvider{{name: "First · ACP"}, {name: "Second · ACP"}}
	a.agent.setProviders(providers, nil)
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 800)
	if err := tt.Click("Local agent"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Second · ACP"); err != nil {
		t.Fatal(err)
	}
	if a.agent.provider != "Second · ACP" {
		t.Fatalf("selection=%q", a.agent.provider)
	}
	a.agent.setProviders(providers, nil)
	if a.agent.provider != "Second · ACP" {
		t.Fatal("refresh lost the selected provider")
	}
	a.agent.setProviders(providers[:1], nil)
	if a.agent.provider != "First · ACP" {
		t.Fatal("removed provider stayed selected")
	}
	a.agent.setProviders(nil, nil)
	tt.Frame()
	if a.agent.provider != "" || !tt.HasText(a.agent.discoveryNotice) {
		t.Fatal("no-agent state missing")
	}
}
