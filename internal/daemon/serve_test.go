package daemon

import (
	"blueline/internal/projectlock"
	"blueline/internal/toolbus"
	"context"
	"encoding/json"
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
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	routed, headless := newProject(t), newProject(t)
	routedRoot, err := canonicalRoot(routed)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(func(root string) toolbus.Handler {
		if root != routedRoot {
			return nil
		}
		return func(_, _, name string, _ json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(map[string]string{"relayed": name})
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	exit := make(chan error, 1)
	go func() { exit <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-exit:
			if err != nil {
				t.Errorf("Run = %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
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
