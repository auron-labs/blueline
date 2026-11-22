package projectlock

import (
	"errors"
	"testing"
)

func TestAcquireExcludesOtherSessionsUntilReleased(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root := t.TempDir()

	first, err := Acquire(root, Holder{Kind: KindWeb, Where: "http://127.0.0.1:7777"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Acquire(root, Holder{Kind: KindDesktop})
	var held *HeldError
	if !errors.As(err, &held) {
		t.Fatalf("second Acquire = %v, want a HeldError", err)
	}
	if held.Holder.Kind != KindWeb || held.Holder.Where != "http://127.0.0.1:7777" || held.Holder.PID == 0 {
		t.Errorf("holder = %+v, want the web session that holds it", held.Holder)
	}

	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second, err := Acquire(root, Holder{Kind: KindDesktop})
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectsLockIndependently(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	a, err := Acquire(t.TempDir(), Holder{Kind: KindDesktop})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Release() }()
	b, err := Acquire(t.TempDir(), Holder{Kind: KindDesktop})
	if err != nil {
		t.Fatalf("a second project: %v", err)
	}
	defer func() { _ = b.Release() }()
}
