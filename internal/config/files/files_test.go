package files

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	path := filepath.Join(dir, "config.toml")
	if err := WriteAtomic(path, []byte("original")); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	if err := os.Symlink(path, path+".tmp"); err != nil {
		t.Fatal(err)
	}

	if err := WriteAtomic(path, []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(old); err != nil || string(got) != "original" {
		t.Fatalf("previous file modified: %q, %v", got, err)
	}
	if got, err := Read(path); err != nil || string(got) != "replacement" {
		t.Fatalf("new file: %q, %v", got, err)
	}
	if got, err := os.Readlink(path + ".tmp"); err != nil || got != path {
		t.Fatalf("unrelated symlink changed: %q, %v", got, err)
	}
	for _, name := range []string{dir, path} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is accessible to other users: %v", name, info.Mode())
		}
	}
}

func TestRefuseSymlinkDestinations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	for _, name := range []string{path, path + ".lock"} {
		if err := os.Symlink("missing", name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Read(path); err == nil {
		t.Error("accepted a symlink for reading")
	}
	if err := WriteAtomic(path, nil); err == nil {
		t.Error("replaced a symlink")
	}
	if unlock, err := Lock(path, true); err == nil {
		unlock()
		t.Error("followed a lock symlink")
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected files after failed update: %v, %v", entries, err)
	}
}
