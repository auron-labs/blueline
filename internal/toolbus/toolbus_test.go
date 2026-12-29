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

func echo(clientID, projectRoot, codeRoot, name string, _ json.RawMessage) (json.RawMessage, error) {
	switch name {
	case "retry":
		return nil, ErrRetry
	case "fail":
		return nil, errors.New("tool failed")
	}
	return json.RawMessage(strconv.Quote(clientID + "|" + projectRoot + "|" + codeRoot + "|" + name)), nil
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

	got, err := Call(ctx, sock, "c1", "/proj", "/code", "list", nil)
	if err != nil || string(got) != `"c1|/proj|/code|list"` {
		t.Fatalf("got %s, %v", got, err)
	}
	if _, err := Call(ctx, sock, "c1", "", "", "retry", nil); !errors.Is(err, ErrRetry) {
		t.Fatalf("want ErrRetry, got %v", err)
	}
	if _, err := Call(ctx, sock, "c1", "", "", "fail", nil); err == nil || err.Error() != "tool failed" {
		t.Fatalf("want the tool's error, got %v", err)
	}

	_, err = Call(ctx, filepath.Join(filepath.Dir(sock), "none.sock"), "c1", "", "", "list", nil)
	if _, ok := errors.AsType[*DialError](err); !ok {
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
	if _, err := Call(context.Background(), sock, "c", "", "", "list", nil); !errors.As(err, &noReply) {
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

	claimAs(t, sock, Control{Owner: OwnerDaemon})
	if _, err := Call(context.Background(), sock, "c", "", "", "list", nil); err != nil {
		t.Fatal(err)
	}
}

func TestHeldLockIsNeverUnlinked(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerDaemon})
	before, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryClaim(sock, echo, Control{Owner: OwnerApp}); !errors.Is(err, ErrHeld) {
		t.Fatalf("want ErrHeld, got %v", err)
	}
	after, err := os.Lstat(sock)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("socket was touched: %v", err)
	}
	if _, err := Call(context.Background(), sock, "c", "", "", "list", nil); err != nil {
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
	if _, err := Call(context.Background(), sock, "c", "", "", "list", nil); err != nil {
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
	if _, ok := errors.AsType[*NoReplyError](err); !ok {
		t.Fatalf("want NoReplyError, got %v", err)
	}
	if d := time.Since(start); d < statusTimeout/2 || d > 3*statusTimeout {
		t.Fatalf("returned after %v", d)
	}
}

// A process that put its own socket at the path keeps it when the claim
// closes, though the claim's listener would unlink the path.
func TestCloseLeavesASocketThatReplacedTheClaims(t *testing.T) {
	sock := shortSocket(t)
	c, err := TryClaim(sock, echo, Control{Owner: OwnerDaemon})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(sock); err != nil {
		t.Fatal(err)
	}
	other, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	other.(*net.UnixListener).SetUnlinkOnClose(false)
	t.Cleanup(func() { _ = other.Close() })
	before, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}

	if replaced, err := c.StopServing(); err != nil || !replaced {
		t.Fatalf("StopServing = %v, %v; want the socket reported replaced", replaced, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Lstat(sock); err != nil || !os.SameFile(before, after) {
		t.Fatalf("the other socket is gone: %v", err)
	}
}

// A frame that cannot be read is answered, so its client does not wait.
func TestUndecodableRequestIsAnswered(t *testing.T) {
	sock := shortSocket(t)
	claimAs(t, sock, Control{Owner: OwnerApp})
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte(`{"type":"tool_request","data":{"request_id":"seven"}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	var reply frame[toolResponse]
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != "tool_response" || reply.Data.Error == "" {
		t.Fatalf("reply = %+v, want an error", reply)
	}
}
