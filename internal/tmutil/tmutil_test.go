package tmutil

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestExclusionStatus(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
[ "$1" = isexcluded ] && [ "$#" = 2 ] || exit 1
printf '%s  %s\n' "$STATUS" "$2"
`
	if err := os.WriteFile(filepath.Join(dir, "tmutil"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"[Included]", "[Excluded]", "unknown"} {
		t.Setenv("STATUS", status)
		got, err := IsExcluded(t.Context(), "/a folder/[Excluded]")
		if got != (status == "[Excluded]") || (err != nil) != (status == "unknown") {
			t.Errorf("%s returned %t, %v", status, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := AddExclusion(ctx, "/test"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled add returned %v", err)
	}
}

func TestListPreservesPathWhitespace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
[ "$1" = -0 ] || exit 1
printf '/a\nb\0/c \0'
`
	if err := os.WriteFile(filepath.Join(dir, "mdfind"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := ListAllExclusions(t.Context())
	if err != nil || !slices.Equal(got, []string{"/a\nb", "/c "}) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestChangesRejectUnsafeTargets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "tmutil"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "", "-p", link, filepath.Join(dir, "tmutil")} {
		if err := RemoveExclusion(t.Context(), path); err == nil {
			t.Errorf("accepted unsafe target %q", path)
		}
	}
	if err := AddExclusion(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
}
