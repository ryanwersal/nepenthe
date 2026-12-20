package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/ryanwersal/nepenthe/internal/state"
)

func setupCLI(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	const tmutil = `#!/bin/sh
case "$1" in
isexcluded)
	case "$2" in
	*/excluded/*) echo "[Excluded] $2" ;;
	*) echo "[Included] $2" ;;
	esac ;;
addexclusion|removeexclusion)
	echo "$1 $2" >> "$HOME/mutations"
	case "$2" in
	*/fail/*) exit 1 ;;
	esac ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(home, "tmutil"), []byte(tmutil), 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

func runCLI(ctx context.Context, input string, args ...string) (string, string, error) {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetIn(strings.NewReader(input))
	var out, logs bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&logs)
	err := root.ExecuteContext(ctx)
	return out.String(), logs.String(), err
}

func makeDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func project(t *testing.T, home, name string) string {
	t.Helper()
	dir := makeDir(t, filepath.Join(home, name, "node_modules"))
	if err := os.WriteFile(filepath.Join(home, name, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func loadState(t *testing.T) state.State {
	t.Helper()
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %q to be absent, got %v", path, err)
	}
}

func TestCLIValidation(t *testing.T) {
	home := setupCLI(t)
	for _, args := range []string{
		"reset --force some-path", "scan unexpected", "status extra", "version extra",
		"version --verbose --quiet", "version --log-format invalid",
	} {
		if _, _, err := runCLI(t.Context(), "", strings.Fields(args)...); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
	out, logs, err := runCLI(t.Context(), "", "version")
	if err != nil || !strings.Contains(out, "nepenthe "+version) || logs != "" {
		t.Fatalf("version = %q, logs = %q, err = %v", out, logs, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, name := range []string{"scan", "status", "reset"} {
		if _, _, err := runCLI(ctx, "", name); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled %s returned %v", name, err)
		}
	}
	assertAbsent(t, filepath.Join(home, "mutations"))
	assertAbsent(t, filepath.Join(home, ".config"))
}

func TestScanDryRunIsReadOnly(t *testing.T) {
	home := setupCLI(t)
	makeDir(t, filepath.Join(home, "Library/Developer/Xcode/DerivedData"))
	project(t, home, "excluded")
	out, _, err := runCLI(t.Context(), "", "scan", "--dry-run")
	if err != nil || !strings.Contains(out, "DerivedData") || strings.Contains(out, "node_modules") {
		t.Fatalf("dry run = %q, err = %v", out, err)
	}
	assertAbsent(t, filepath.Join(home, "mutations"))
	assertAbsent(t, filepath.Join(home, ".config"))
}

func TestScanAndStatusHonorConfiguredPaths(t *testing.T) {
	home := setupCLI(t)
	project(t, home, "disabled")
	custom := makeDir(t, filepath.Join(home, "cache"))
	dir := makeDir(t, filepath.Join(home, ".config/nepenthe"))
	cfg := fmt.Sprintf(`enabledCategories = ["vms"]
[[customFixedPaths]]
path = %q
ecosystem = "Example"
[[customFixedPaths]]
path = %q
ecosystem = "Example"
`, custom, custom)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"scan", "--dry-run"}, {"status"}} {
		out, _, err := runCLI(t.Context(), "", args...)
		if err != nil || strings.Count(out, "Example") != 1 || strings.Contains(out, "node_modules") {
			t.Errorf("%v = %q, err = %v", args, out, err)
		}
	}
	assertAbsent(t, filepath.Join(home, "mutations"))
}

func TestScanHonorsSavedConsentWithoutTerminal(t *testing.T) {
	home := setupCLI(t)
	makeDir(t, filepath.Join(home, "Library/Developer/Xcode/DerivedData"))
	docker := makeDir(t, filepath.Join(home, ".docker"))
	dir := makeDir(t, filepath.Join(home, ".config/nepenthe"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[consent.categories]\ncontainers = true\ndev-caches = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t.Context(), "", "scan"); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t); len(got.Exclusions) != 1 || got.Exclusions[0].Path != docker {
		t.Fatalf("tracked: %+v", got.Exclusions)
	}
}

func TestScanPartialFailureTracksOnlySuccessfulAdds(t *testing.T) {
	home := setupCLI(t)
	ok := project(t, home, "ok")
	project(t, home, "excluded")
	fail := project(t, home, "fail")
	_, logs, err := runCLI(t.Context(), "", "scan", "--quiet")
	if err == nil || !strings.Contains(logs, fail) {
		t.Fatalf("scan logs = %q, err = %v", logs, err)
	}
	st := loadState(t)
	if len(st.Exclusions) != 1 || st.Exclusions[0].Path != ok {
		t.Fatalf("tracked = %+v", st.Exclusions)
	}
	calls, err := os.ReadFile(filepath.Join(home, "mutations"))
	if err != nil || strings.Contains(string(calls), "excluded") {
		t.Fatalf("mutations = %q, err = %v", calls, err)
	}
}

func TestResetRetainsFailedEntries(t *testing.T) {
	home := setupCLI(t)
	ok := project(t, home, "ok")
	fail := project(t, home, "fail")
	st := state.State{Version: 1}
	for _, path := range []string{ok, fail, filepath.Join(home, "missing")} {
		state.AddExclusion(&st, path, "dependencies", "sticky", "Node.js")
	}
	st.Exclusions[1].ExcludedAt = "2024-01-01T00:00:00Z"
	want := st.Exclusions[1]
	if err := state.Save(st); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		input string
		args  []string
	}{
		{"yes\n", []string{"reset", "--dry-run", "--force"}},
		{"yesterday\n", []string{"reset"}},
		{"", []string{"reset"}},
	} {
		if _, _, err := runCLI(t.Context(), tc.input, tc.args...); err != nil {
			t.Fatal(err)
		}
		assertAbsent(t, filepath.Join(home, "mutations"))
		if got := loadState(t); len(got.Exclusions) != 3 {
			t.Fatalf("tracked = %+v", got.Exclusions)
		}
	}

	out, _, err := runCLI(t.Context(), "YES\n", "reset")
	if err == nil || !strings.Contains(out, "Removed 1 exclusions, 1 stale, 1 failed") {
		t.Fatalf("reset = %q, err = %v", out, err)
	}
	got := loadState(t)
	if len(got.Exclusions) != 1 || got.Exclusions[0] != want {
		t.Fatalf("tracked = %+v, want %+v", got.Exclusions, want)
	}
}

func TestResetConfirmationErrors(t *testing.T) {
	if ok, err := confirmReset(t.Context(), iotest.ErrReader(io.ErrUnexpectedEOF)); ok || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read failure = %v, %v", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := io.Pipe()
	defer func() { _ = w.Close() }()
	cancel()
	if ok, err := confirmReset(ctx, r); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled confirmation = %v, %v", ok, err)
	}
}

func TestCancellationStopsQueuedMutations(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	var c cli
	_, err := c.mutate(ctx, 40, func(i int) error {
		calls.Add(1)
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || calls.Load() == 0 || calls.Load() > 16 {
		t.Fatalf("mutations = %d, err = %v", calls.Load(), err)
	}
}

func TestResetRetainsUnremovedPaths(t *testing.T) {
	for _, name := range []string{"replaced directory", "missing interpreter"} {
		t.Run(name, func(t *testing.T) {
			home := setupCLI(t)
			path := filepath.Join(home, "cache")
			if name == "replaced directory" {
				if err := os.Symlink(home, path); err != nil {
					t.Fatal(err)
				}
			} else {
				makeDir(t, path)
				if err := os.WriteFile(filepath.Join(home, "tmutil"), []byte("#!/missing/interpreter\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			st := state.State{Version: 1}
			state.AddExclusion(&st, path, "custom", "sticky", "Example")
			if err := state.Save(st); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runCLI(t.Context(), "", "reset", "--force"); err == nil {
				t.Fatal("expected reset to fail")
			}
			assertAbsent(t, filepath.Join(home, "mutations"))
			if got := loadState(t); !state.IsTracked(&got, path) {
				t.Fatal("existing directory was marked stale")
			}
		})
	}
}
