package daemon

import (
	"blueline/internal/appdata"
	"blueline/internal/hideconsole"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Spawn starts a detached daemon. It is a variable so tests can run the
// daemon in their own process; a test binary must never re-execute itself
// here unless its TestMain turns `daemon run` into the daemon.
var Spawn = func() error { return spawnDaemon() }

// spawnEnvDrop is what the daemon must not inherit: a turn's token and
// project belong to the relay that spawned it, and a named socket would not
// be the shared one.
var spawnEnvDrop = []string{toolhost.AgentTurnEnv, toolhost.ProjectRootEnv, toolhost.ToolSocketEnv}

func spawnDaemon(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("start the Blueline background process: %w", err)
	}
	dir, err := appdata.RuntimeDir()
	if err != nil {
		return fmt.Errorf("start the Blueline background process: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("start the Blueline background process: %w", err)
	}
	cmd := hideconsole.CommandContext(context.Background(), exe, append([]string{"daemon", "run"}, args...)...)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return slices.ContainsFunc(spawnEnvDrop, func(name string) bool { return strings.HasPrefix(kv, name+"=") })
	})
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the Blueline background process: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
