package toolbus

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// shortSocket is a socket path in a temp dir short enough for a unix socket.
func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "tb") //nolint:usetesting // t.TempDir paths can pass the socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "blueline.sock")
}

func echo(clientID, projectRoot, name string, _ json.RawMessage) (json.RawMessage, error) {
	switch name {
	case "retry":
		return nil, ErrRetry
	case "fail":
		return nil, errors.New("tool failed")
	}
	return json.RawMessage(strconv.Quote(clientID + "|" + projectRoot + "|" + name)), nil
}

func claimAs(t *testing.T, sock string, ctl Control) *Claim {
	t.Helper()
	c, err := TryClaim(sock, echo, ctl)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCallCarriesRootAndDistinguishesFailures(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerApp})
	ctx := context.Background()

	got, err := Call(ctx, sock, "c1", "/proj", "list", nil)
	if err != nil || string(got) != `"c1|/proj|list"` {
		t.Fatalf("got %s, %v", got, err)
	}
	if _, err := Call(ctx, sock, "c1", "", "retry", nil); !errors.Is(err, ErrRetry) {
		t.Fatalf("want ErrRetry, got %v", err)
	}
	if _, err := Call(ctx, sock, "c1", "", "fail", nil); err == nil || err.Error() != "tool failed" {
		t.Fatalf("want the tool's error, got %v", err)
	}

	var dial *DialError
	_, err = Call(ctx, filepath.Join(filepath.Dir(sock), "none.sock"), "c1", "", "list", nil)
	if !errors.As(err, &dial) {
		t.Fatalf("want DialError, got %v", err)
	}
}

func TestCallWithoutReplyIsNotRetryable(t *testing.T) {
	sock := shortSocket(t)
	ln, err := net.Listen("unix", sock) //nolint:noctx // test fixture
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_ = c.Close()
		}
	}()
	var noReply *NoReplyError
	if _, err := Call(context.Background(), sock, "c", "", "list", nil); !errors.As(err, &noReply) {
		t.Fatalf("want NoReplyError, got %v", err)
	}
}

func TestClaimClearsStaleSocket(t *testing.T) {
	sock := shortSocket(t)
	stale, err := net.Listen("unix", sock) //nolint:noctx // test fixture
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = stale.Close()

	c := claimAs(t, sock, Control{Owner: OwnerDaemon})
	if _, err := Call(context.Background(), sock, "c", "", "list", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(sock)
	if err != nil || !os.SameFile(info, c.SocketFile()) {
		t.Fatalf("path should hold the claim's socket: %v", err)
	}
}

func TestHeldLockIsNeverUnlinked(t *testing.T) {
	sock := shortSocket(t)
	owner := claimAs(t, sock, Control{Owner: OwnerDaemon})
	before, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryClaim(sock, echo, Control{Owner: OwnerApp}); !errors.Is(err, ErrHeld) {
		t.Fatalf("want ErrHeld, got %v", err)
	}
	after, err := os.Lstat(sock)
	if err != nil || !os.SameFile(before, after) || !os.SameFile(after, owner.SocketFile()) {
		t.Fatalf("socket was touched: %v", err)
	}
	if _, err := Call(context.Background(), sock, "c", "", "list", nil); err != nil {
		t.Fatalf("owner no longer serves: %v", err)
	}
}

func TestStatusAndReleaseRefusedByApp(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerApp})
	ctx := context.Background()
	st, err := QueryStatus(ctx, sock)
	if err != nil || st.Owner != OwnerApp || st.PID != os.Getpid() || st.Build == "" || st.Executable == "" {
		t.Fatalf("status %+v, %v", st, err)
	}
	if err := Release(ctx, sock); err == nil {
		t.Fatal("the app must refuse release")
	}
}

func TestTakeoverGetsLockAfterRelease(t *testing.T) {
	sock := shortSocket(t)
	var daemon *Claim
	released := make(chan struct{}, 4)
	ctl := Control{Owner: OwnerDaemon, Release: func() error {
		released <- struct{}{}
		return daemon.Close()
	}}
	daemon = claimAs(t, sock, ctl)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Takeover(ctx, sock, echo, Control{Owner: OwnerApp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if len(released) != 1 {
		t.Fatalf("release sent %d times", len(released))
	}
	st, err := QueryStatus(ctx, sock)
	if err != nil || st.Owner != OwnerApp {
		t.Fatalf("new owner status %+v, %v", st, err)
	}
}

func TestTakeoverStopsWhenAppOwns(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerApp})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := Takeover(ctx, sock, echo, Control{Owner: OwnerApp}); !errors.Is(err, ErrOwnedByApp) {
		t.Fatalf("want ErrOwnedByApp, got %v", err)
	}
}

func TestTakeoverTimesOutWhenOwnerStays(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerDaemon, Release: func() error { return errors.New("busy") }})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := Takeover(ctx, sock, echo, Control{Owner: OwnerApp}); !errors.Is(err, ErrHeld) {
		t.Fatalf("want ErrHeld, got %v", err)
	}
	if _, err := Call(context.Background(), sock, "c", "", "list", nil); err != nil {
		t.Fatalf("owner no longer serves: %v", err)
	}
}

func TestControlToSilentPeerFailsAtDeadline(t *testing.T) {
	sock := shortSocket(t)
	ln, err := net.Listen("unix", sock) //nolint:noctx // test fixture
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
		}
	}()
	start := time.Now()
	_, err = QueryStatus(context.Background(), sock)
	var noReply *NoReplyError
	if !errors.As(err, &noReply) {
		t.Fatalf("want NoReplyError, got %v", err)
	}
	if d := time.Since(start); d < statusTimeout/2 || d > 3*statusTimeout {
		t.Fatalf("returned after %v", d)
	}
}

func TestClaimServesTheExtensionAPIUntilClose(t *testing.T) {
	c, err := TryClaim(shortSocket(t), echo, Control{Owner: OwnerApp})
	if err != nil {
		t.Fatal(err)
	}
	if c.ExtensionAPIError() != nil {
		t.Fatal(c.ExtensionAPIError())
	}
	addr := c.ExtensionAPIAddr()
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatalf("API not listening: %v", err)
	}
	_ = conn.Close()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", addr); err == nil {
		_ = conn.Close()
		t.Fatal("API still listening after Close")
	}
}

func TestClaimStandsWhenTheExtensionPortIsTaken(t *testing.T) {
	taken, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	extensionAddrOverride = taken.Addr().String()
	defer func() { extensionAddrOverride = "" }()
	c := claimAs(t, shortSocket(t), Control{Owner: OwnerApp})
	if c.ExtensionAPIError() == nil {
		t.Fatal("expected the bind error")
	}
}
