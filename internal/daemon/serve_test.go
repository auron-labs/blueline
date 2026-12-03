package daemon

import (
	"blueline/internal/projectlock"
	"blueline/internal/toolbus"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCallsOnAProjectAnotherSessionHoldsAreRefused(t *testing.T) {
	d := startDaemon(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	root := newProject(t)
	lock, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindDesktop})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.call("c", root, "list_designs", map[string]any{}); err == nil || !strings.Contains(err.Error(), "open in the Blueline app") {
		t.Fatalf("call on a held project = %v, want it refused", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	d.mustCall(t, "c", root, "list_designs", map[string]any{})
}

func TestServerRoutesHeldProjectsAndYieldsTheRest(t *testing.T) {
	routed, headless := newProject(t), newProject(t)
	routedRoot, err := canonicalRoot(routed)
	if err != nil {
		t.Fatal(err)
	}
	srv, _ := runServer(t, func(root string) toolbus.Handler {
		if root != routedRoot {
			return nil
		}
		return func(_, _, name string, _ json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(map[string]string{"relayed": name})
		}
	})
	d := &testDaemon{sock: toolbus.AppSocketPath()}
	deadline := time.Now().Add(5 * time.Second)
	for !toolbus.Reachable(d.sock) {
		if time.Now().After(deadline) {
			t.Fatal("the server never listened")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if out := d.mustCall(t, "c", routed, "list_designs", map[string]any{}); out["relayed"] != "list_designs" {
		t.Errorf("call on the routed project = %v, want it relayed", out)
	}

	d.mustCall(t, "c", headless, "list_designs", map[string]any{})
	if _, err := projectlock.Acquire(headless, projectlock.Holder{Kind: projectlock.KindWeb}); !projectlock.IsHeld(err) {
		t.Fatalf("Acquire while the headless host has the project = %v, want it held", err)
	}
	headlessRoot, err := canonicalRoot(headless)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Yield(headlessRoot); err != nil {
		t.Fatal(err)
	}
	lock, err := projectlock.Acquire(headless, projectlock.Holder{Kind: projectlock.KindWeb})
	if err != nil {
		t.Fatalf("Acquire after Yield: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

// runServer runs a Server on a fresh home folder until the test ends.
func runServer(t *testing.T, route func(string) toolbus.Handler) (*Server, chan error) {
	t.Helper()
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	srv := NewServer(route, "http://127.0.0.1:7420")
	ctx, cancel := context.WithCancel(context.Background())
	exit := make(chan error, 1)
	go func() { exit <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-exit:
			_ = err
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
		}
	})
	return srv, exit
}

func waitReady(t *testing.T, srv *Server) {
	t.Helper()
	select {
	case <-srv.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("the server never claimed the socket")
	}
}

func TestServerStatusReportsURLAndNeverIdlesOut(t *testing.T) {
	old := idleTimeout
	idleTimeout = 50 * time.Millisecond
	t.Cleanup(func() { idleTimeout = old })
	srv, exit := runServer(t, nil)
	waitReady(t, srv)
	time.Sleep(300 * time.Millisecond)
	select {
	case err := <-exit:
		t.Fatalf("the server left while idle: %v", err)
	default:
	}
	st, err := Owner(context.Background())
	if err != nil || st.Owner != toolbus.OwnerDaemon || st.URL != "http://127.0.0.1:7420" {
		t.Fatalf("status = %+v, %v; want the daemon with the web UI URL", st, err)
	}
}

func TestStopEndsAServingDaemon(t *testing.T) {
	srv, exit := runServer(t, nil)
	waitReady(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := Stop(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exit:
		exit <- err // for the cleanup that waits for the exit
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server kept running after stop")
	}
	if toolbus.LockHeld(toolbus.AppSocketPath()) {
		t.Error("the socket lock is still held")
	}
}

func TestServerTakesOverARunningDaemon(t *testing.T) {
	old := startDaemon(t)
	srv := NewServer(nil, "http://x")
	ctx, cancel := context.WithCancel(context.Background())
	exit := make(chan error, 1)
	go func() { exit <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-exit; err != nil {
			t.Error(err)
		}
	})
	waitReady(t, srv)
	old.waitLeft(t)
	if st, err := Owner(ctx); err != nil || st.URL != "http://x" {
		t.Fatalf("owner after takeover = %+v, %v", st, err)
	}
}

func TestServerRefusesWhileTheAppOwnsTheSocket(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app, err := toolbus.TryClaim(toolbus.AppSocketPath(), func(string, string, string, json.RawMessage) (json.RawMessage, error) { return nil, nil }, toolbus.Control{Owner: toolbus.OwnerApp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	if err := NewServer(nil, "").Run(context.Background()); !errors.Is(err, ErrAppRunning) {
		t.Fatalf("Run = %v, want ErrAppRunning", err)
	}
}

func TestServerFailsWhenTheDaemonWillNotLeave(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	stubborn, err := toolbus.TryClaim(toolbus.AppSocketPath(), func(string, string, string, json.RawMessage) (json.RawMessage, error) { return nil, nil },
		toolbus.Control{Owner: toolbus.OwnerDaemon, Release: func() error { return errors.New("busy") }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stubborn.Close() })
	old := takeoverWait
	takeoverWait = 300 * time.Millisecond
	t.Cleanup(func() { takeoverWait = old })
	err = NewServer(nil, "").Run(context.Background())
	if err == nil || errors.Is(err, ErrAppRunning) {
		t.Fatalf("Run = %v, want a takeover timeout error", err)
	}
}
