package scanner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func TestMeasureSizesDiskUsage(t *testing.T) {
	dir := t.TempDir()
	sub := makeDir(t, filepath.Join(dir, "sub"))
	file := filepath.Join(sub, "sparse")
	makeFile(t, file)
	if err := os.Truncate(file, 64<<20); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(file, filepath.Join(dir, "hard link")); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	makeFile(t, filepath.Join(other, "outside"))
	link := filepath.Join(dir, "symlink")
	makeLink(t, other, link)

	var allocated int64
	for _, path := range []string{dir, sub, file, link} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		allocated += info.Sys().(*syscall.Stat_t).Blocks * 512
	}
	input := []ScanResult{{Path: dir, Ecosystem: "Example"}, {Path: link + "/"}, {Path: t.TempDir()}}
	got := MeasureSizes(t.Context(), input)
	want := ScanResult{Path: dir, Ecosystem: "Example", SizeBytes: allocated, FileCount: 3}
	if got[0] != want || input[0] != want {
		t.Errorf("measured = %+v, want %+v in place", got[0], want)
	}
	if got[1].FileCount != 0 || got[1].SizeBytes != 0 || got[2].FileCount != 0 {
		t.Errorf("unexpected measurements: %+v", got[1:])
	}
}

func TestMeasureSizesStreamOriginalIndices(t *testing.T) {
	dir := t.TempDir()
	makeFile(t, filepath.Join(dir, "file"))
	input := []ScanResult{{Path: dir}, {Path: filepath.Join(dir, "missing")}, {Path: dir + "/."}}
	before := slices.Clone(input)
	got := make(map[int]SizeMeasurement)
	MeasureSizesStream(t.Context(), input, func(m SizeMeasurement) {
		if _, ok := got[m.Index]; ok {
			t.Errorf("duplicate index %d", m.Index)
		}
		got[m.Index] = m
	})
	if len(got) != len(input) || got[0].FileCount != 1 || got[2].FileCount != 1 ||
		got[0].SizeBytes != got[2].SizeBytes || got[1] != (SizeMeasurement{Index: 1}) {
		t.Errorf("unexpected measurements: %+v", got)
	}
	if !slices.Equal(input, before) {
		t.Errorf("stream mutated input: %+v", input)
	}
}

func TestMeasureSizesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	input := []ScanResult{{Path: dir, FileCount: 42}, {Path: dir}}
	callbacks := 0
	MeasureSizesStream(ctx, input, func(SizeMeasurement) {
		callbacks++
		cancel()
	})
	if callbacks != 1 {
		t.Fatalf("got %d callbacks, want one", callbacks)
	}
	if got := MeasureSizes(ctx, input); got[0].FileCount != 42 {
		t.Errorf("canceled measurement overwrote existing count: %+v", got)
	}
}

func TestReadDirBatchesAndCancellation(t *testing.T) {
	dir := t.TempDir()
	for i := range 300 {
		makeFile(t, filepath.Join(dir, fmt.Sprint(i)))
	}
	if got := MeasureSizes(t.Context(), []ScanResult{{Path: dir}}); got[0].FileCount != 300 {
		t.Errorf("file count = %d, want 300", got[0].FileCount)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	visited := 0
	err := readDir(ctx, dir, func(os.DirEntry) {
		visited++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || visited != 1 {
		t.Errorf("readDir visited %d entries, err = %v", visited, err)
	}
}
