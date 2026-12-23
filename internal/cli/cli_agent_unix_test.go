//go:build !windows

package cli

import (
	"blueline/internal/cliexit"
	"blueline/internal/poll"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAgentCommandInterruptKeepsAValidDesign(t *testing.T) {
	installFakeCodex(t, "wait")
	ready := filepath.Join(t.TempDir(), "ready")
	t.Setenv(fakeReadyEnv, ready)
	_, out := newProjectDir(t)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if poll.Until(ctx, 20*time.Millisecond, func() bool { _, err := os.Stat(ready); return err == nil }) != nil {
			t.Error("the agent never made its edit")
			return
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Error(err)
		}
	}()
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != cliexit.Interrupted {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, out); len(names) != 1 {
		t.Fatalf("the interrupted run left frames %v", names)
	}
}
