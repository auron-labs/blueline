package cli

import (
	"blueline/internal/daemon"
	"blueline/internal/daemon/server"
	"blueline/internal/docpath"
	"blueline/internal/poll"
	"blueline/internal/toolbus"
	"context"
	"fmt"
	"net"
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
	if err := os.MkdirAll(filepath.Join(root, docpath.DesignDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, docpath.DesignDirName, "a.ble"), []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := appSocket(t)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// A daemon started by a client that lost the race may still be coming up.
		var stopErr error
		if poll.Until(ctx, 20*time.Millisecond, func() bool {
			if !toolbus.LockHeld(sock) {
				return true
			}
			_, stopErr = daemon.Stop(ctx)
			return false
		}) != nil {
			t.Errorf("stop the daemon: %v", stopErr)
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
			client := &daemon.Client{ID: fmt.Sprintf("client-%d", i), MayStart: true}
			out, err := client.Call(ctx, root, "", "list_designs", nil)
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

func TestServeFlagsNeedServe(t *testing.T) {
	for _, args := range [][]string{{"daemon", "run", "--port", "7421"}, {"daemon", "start", "--host", "127.0.0.1"}} {
		_, errOut, code := runCLI(t, "", args...)
		if code == 0 || !strings.Contains(errOut, "--host and --port need --serve") {
			t.Errorf("%v: code %d, stderr %q; want the flags refused", args, code, errOut)
		}
	}
}

// A port that is taken fails before the tool socket is: the daemon that owns
// it must keep running.
func TestServeOnABusyPortLeavesTheDaemonAlone(t *testing.T) {
	home, err := os.MkdirTemp("", "bc") //nolint:usetesting // t.TempDir paths can pass the unix socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	exit := make(chan error, 1)
	go func() { exit <- server.Run("127.0.0.1:0") }()
	listening, stopWaiting := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopWaiting()
	if poll.Until(listening, 10*time.Millisecond, func() bool { _, err := daemon.Owner(listening); return err == nil }) != nil {
		t.Fatal("the daemon never listened")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := daemon.Stop(ctx); err != nil {
			t.Error(err)
		}
		if err := <-exit; err != nil {
			t.Error(err)
		}
	})

	busy, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	addr := busy.Addr().String()
	host, port, _ := net.SplitHostPort(addr)

	for _, cmd := range []string{"serve", "daemon run --serve"} {
		args := append(strings.Fields(cmd), "--host", host, "--port", port)
		_, errOut, code := runCLI(t, "", args...)
		if code == 0 || !strings.Contains(errOut, addr) {
			t.Errorf("%s: code %d, stderr %q; want a failure naming %s", cmd, code, errOut, addr)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if st, err := daemon.Owner(ctx); err != nil || st.Owner != toolbus.OwnerDaemon || st.PID != os.Getpid() {
		t.Fatalf("owner after the failed serve = %+v, %v; want the daemon still running", st, err)
	}
}

func appSocket(t *testing.T) string {
	t.Helper()
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	return sock
}
