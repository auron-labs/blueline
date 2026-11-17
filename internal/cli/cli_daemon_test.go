package cli

import (
	"blueline/internal/daemon"
	"blueline/internal/projects"
	"blueline/internal/toolbus"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Eight agents start at once against an empty home: the real spawn starts
// this test binary as `daemon run`, one of those holds the lock, and every
// call is answered by it.
func TestConcurrentClientsShareOneDaemon(t *testing.T) {
	home, err := os.MkdirTemp("", "bc") //nolint:usetesting // t.TempDir paths can pass the unix socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	root := filepath.Join(home, "project")
	if err := os.MkdirAll(filepath.Join(root, projects.DesignDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, projects.DesignDirName, "a.ble"), []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := toolbus.AppSocketPath()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// A daemon started by a client that lost the race may still be coming up.
		for toolbus.LockHeld(sock) {
			if _, err := daemon.Stop(ctx); err != nil && ctx.Err() != nil {
				t.Errorf("stop the daemon: %v", err)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})

	const clients = 8
	errs := make([]error, clients)
	replies := make([]string, clients)
	var wg sync.WaitGroup
	for i := range clients {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			out, err := daemon.Call(ctx, fmt.Sprintf("client-%d", i), root, "list_designs", nil, true)
			errs[i], replies[i] = err, string(out)
		})
	}
	wg.Wait()
	for i := range clients {
		if errs[i] != nil || !strings.Contains(replies[i], "a.ble") {
			t.Errorf("client %d: %v %s", i, errs[i], replies[i])
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	owner, err := daemon.Owner(ctx)
	if err != nil || owner.Owner != toolbus.OwnerDaemon || owner.PID == os.Getpid() {
		t.Fatalf("owner = %+v, %v; want a daemon process of its own", owner, err)
	}
	if !toolbus.LockHeld(sock) {
		t.Fatal("no process holds the lock")
	}
}
