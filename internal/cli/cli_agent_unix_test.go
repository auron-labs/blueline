//go:build !windows

package cli

import (
	"blueline/internal/cliexit"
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
		for range 500 {
			if _, err := os.Stat(ready); err == nil {
				if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
					t.Error(err)
				}
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != cliexit.Interrupted {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, out); len(names) != 1 {
		t.Fatalf("the interrupted run left frames %v", names)
	}
}
