package server

import (
	"blueline/internal/daemon"
	"blueline/internal/toolbus"
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

// staleDaemon owns the shared socket as a daemon built from another binary
// would: it reports another build and leaves when released.
func staleDaemon(t *testing.T, sock string) (released *atomic.Bool) {
	t.Helper()
	lock := flock.New(strings.TrimSuffix(sock, ".sock") + ".lock")
	if held, err := lock.TryLock(); err != nil || !held {
		t.Fatalf("lock: %v %v", held, err)
	}
	ln, err := net.Listen("unix", sock) //nolint:noctx // test fixture
	if err != nil {
		t.Fatal(err)
	}
	released = &atomic.Bool{}
	leave := func() {
		_ = ln.Close()
		_ = lock.Unlock()
	}
	t.Cleanup(leave)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						Type string `json:"type"`
						Data struct {
							RequestID int    `json:"request_id"`
							Op        string `json:"op"`
						} `json:"data"`
					}
					if json.Unmarshal(sc.Bytes(), &req) != nil || req.Type != "control_request" {
						continue
					}
					data := map[string]any{"request_id": req.Data.RequestID}
					switch req.Data.Op {
					case "status":
						data["status"] = toolbus.Status{Owner: toolbus.OwnerDaemon, PID: 1, Build: "an older build"}
					case "release":
						released.Store(true)
						leave()
					}
					raw, _ := json.Marshal(map[string]any{"type": "control_response", "data": data})
					_, _ = c.Write(append(raw, '\n'))
				}
			}()
		}
	}()
	return released
}

func TestCallReplacesADaemonFromAnotherBuild(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sock := appSocket(t)
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	released := staleDaemon(t, sock)

	exit := make(chan error, 1)
	var spawned atomic.Int32
	previous := daemon.Spawn
	daemon.Spawn = func() error {
		spawned.Add(1)
		go func() { exit <- Run(testAPIAddr) }()
		return nil
	}
	t.Cleanup(func() {
		daemon.Spawn = previous
		if spawned.Load() == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := daemon.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
		if err := <-exit; err != nil {
			t.Errorf("Run returned %v", err)
		}
	})

	root := newProject(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := &daemon.Client{ID: "c", MayStart: true}
	if _, err := client.Call(ctx, root, "", "list_designs", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if !released.Load() {
		t.Error("the daemon from another build was not asked to leave")
	}
	if n := spawned.Load(); n != 1 {
		t.Errorf("spawned %d daemons, want 1", n)
	}
	st, err := daemon.Owner(ctx)
	if err != nil || !st.SameBuild(toolbus.SelfStatus(toolbus.OwnerDaemon)) {
		t.Errorf("owner after the call: %+v, %v", st, err)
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
