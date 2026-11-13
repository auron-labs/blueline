package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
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
			"Gemini CLI": {"--acp"}, "OpenCode": {"acp"}, "Kimi Code CLI": {"acp"}, "Kiro CLI": {"acp", "--agent-engine=v3"}, "Codex · CLI": nil,
		}},
		{"adapter without base CLI", []string{"codex-acp", "claude-agent-acp"}, map[string][]string{"Codex ACP": {}, "Claude Agent ACP": {}}},
		{"any installed ACP harness", []string{"goose"}, map[string][]string{"Goose": {"acp"}}},
		{"base CLI without adapter", []string{"claude"}, map[string][]string{"Claude Code · CLI": nil}},
		{"config without executable", nil, map[string][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("PATH", bin)
			if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.executables {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			providers, err := DetectProviders()
			if err != nil {
				t.Fatal(err)
			}
			got := map[string][]string{}
			for _, provider := range providers {
				got[provider.Name] = provider.args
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
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	providers, err := DetectProviders()
	if err != nil || len(providers) != 0 {
		t.Fatalf("relative executables were offered: %v, %v", providers, err)
	}
}
