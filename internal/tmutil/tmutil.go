package tmutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var (
	ErrNotFound         = errors.New("tmutil not found — is this macOS?")
	ErrMissingDirectory = errors.New("exclusion directory no longer exists")
)

func AssertAvailable() error {
	if _, err := exec.LookPath("tmutil"); err != nil {
		return ErrNotFound
	}
	return nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return string(out), nil
}

func changeExclusion(ctx context.Context, action, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" || !utf8.ValidString(path) {
		return fmt.Errorf("unsafe directory path %q", path)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %q", ErrMissingDirectory, path)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", path)
	}
	_, err = run(ctx, "tmutil", action, path)
	return err
}

func IsExcluded(ctx context.Context, path string) (bool, error) {
	if !filepath.IsAbs(path) {
		return false, fmt.Errorf("expected an absolute path, got %q", path)
	}
	out, err := run(ctx, "tmutil", "isexcluded", path)
	if err != nil {
		return false, err
	}
	out = strings.TrimSpace(out)
	switch {
	case strings.HasPrefix(out, "[Excluded]"):
		return true, nil
	case strings.HasPrefix(out, "[Included]"):
		return false, nil
	default:
		return false, fmt.Errorf("unexpected tmutil isexcluded output: %q", out)
	}
}

func AddExclusion(ctx context.Context, path string) error {
	return changeExclusion(ctx, "addexclusion", path)
}

func RemoveExclusion(ctx context.Context, path string) error {
	return changeExclusion(ctx, "removeexclusion", path)
}

func ListAllExclusions(ctx context.Context) ([]string, error) {
	out, err := run(ctx, "mdfind", "-0", "com_apple_backup_excludeItem = 'com.apple.backupd'")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}
