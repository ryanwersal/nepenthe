package consent

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ryanwersal/nepenthe/internal/config"
)

func TestCheckCategoryConsentNonInteractive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	input, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = input
	t.Cleanup(func() {
		os.Stdin = stdin
		_ = input.Close()
	})

	var out strings.Builder
	for _, tc := range []struct {
		category string
		saved    map[string]bool
		want     bool
	}{
		{"dependencies", nil, true},
		{"containers", nil, false},
		{"containers", map[string]bool{"containers": true}, true},
		{"dev-caches", map[string]bool{"dev-caches": false}, false},
	} {
		cfg := config.Config{Consent: config.Consent{Categories: tc.saved}}
		got, err := CheckCategoryConsent(t.Context(), tc.category, cfg, &out)
		if err != nil || got != tc.want {
			t.Errorf("%s with %v: got %v, %v", tc.category, tc.saved, got, err)
		}
	}
	if out.Len() != 0 {
		t.Errorf("unexpected prompt %q", out.String())
	}
	cfg, err := config.Load()
	if err != nil || len(cfg.Consent.Categories) != 0 {
		t.Fatalf("non-interactive decision persisted: %+v, %v", cfg.Consent, err)
	}
}

func TestPromptRemembersChoice(t *testing.T) {
	for _, key := range []byte{'Y', 'n', '\r'} {
		t.Setenv("HOME", t.TempDir())
		calls := 0
		for range 2 {
			answer, err := prompt("containers", "Docker", io.Discard, func() (byte, error) {
				calls++
				return key, nil
			})
			if err != nil || answer != (key == 'Y') {
				t.Fatalf("key %q: got %v, %v", key, answer, err)
			}
		}
		if calls != 1 {
			t.Errorf("prompted %d times for key %q", calls, key)
		}
	}
}

func TestPromptFailuresDoNotGrantConsent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out strings.Builder
	if ok, err := prompt("containers", "Docker", &out, func() (byte, error) { return 0, io.EOF }); ok || !errors.Is(err, io.EOF) {
		t.Fatalf("read failure: %v, %v", ok, err)
	}
	if ok, err := prompt("containers", "Docker", &out, func() (byte, error) { return 3, nil }); ok || err == nil {
		t.Fatalf("interruption: %v, %v", ok, err)
	}
	cfg, err := config.Load()
	if err != nil || len(cfg.Consent.Categories) != 0 {
		t.Fatalf("failed prompt persisted: %+v, %v", cfg.Consent, err)
	}
	ok, err := prompt("containers", "Docker", &out, func() (byte, error) {
		t.Setenv("HOME", "")
		return 'y', nil
	})
	if ok || err == nil || strings.Contains(out.String(), "enabled") {
		t.Fatalf("failed save: %v, %v, %q", ok, err, out.String())
	}
}

func TestPromptWriteFailureSkipsInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r, w := io.Pipe()
	_ = r.Close()
	defer func() { _ = w.Close() }()
	ok, err := prompt("dev-caches", "Xcode", w, func() (byte, error) {
		t.Fatal("read input after failing to display the prompt")
		return 0, nil
	})
	if ok || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write failure: %v, %v", ok, err)
	}
}

func TestInterruptPendingInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- ReadResponse(ctx, r, func(reader io.Reader) error {
			close(started)
			_, err := io.ReadFull(reader, make([]byte, 1))
			return err
		})
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupted read: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read remained blocked")
	}
	if _, err := w.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || b[0] != 'y' {
		t.Fatalf("input unavailable after cancellation: %q, %v", b, err)
	}
}
