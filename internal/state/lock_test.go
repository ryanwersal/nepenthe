package state

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestLockAcrossProcesses(t *testing.T) {
	const childHome = "NEPENTHE_TEST_LOCK_HOME"
	if home := os.Getenv(childHome); home != "" {
		t.Setenv("HOME", home)
		unlock, err := Lock()
		if err == nil {
			unlock()
			t.Fatal("acquired a lock held by the parent")
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			t.Fatalf("expected a busy lock, got %v", err)
		}
		return
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("held", func(t *testing.T) {
		unlock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()

		s := State{Version: 1}
		if err := Save(s); err != nil {
			t.Fatal(err)
		}
		AddExclusion(&s, "/a", "dependencies", "sticky", "Node.js")
		if err := Save(s); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestLockAcrossProcesses$")
		cmd.Env = append(os.Environ(), childHome+"="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("checking lock contention: %v\n%s", err, out)
		}
	})

	unlock, err := Lock()
	if err != nil {
		t.Fatalf("reacquiring released lock: %v", err)
	}
	unlock()
}
