package scanner

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

func MeasureSizes(ctx context.Context, results []ScanResult) []ScanResult {
	MeasureSizesStream(ctx, results, func(m SizeMeasurement) {
		results[m.Index].SizeBytes = m.SizeBytes
		results[m.Index].FileCount = m.FileCount
	})
	return results
}

// SizeMeasurement is the result of measuring a single directory.
type SizeMeasurement struct {
	Index     int
	SizeBytes int64
	FileCount int64
}

// MeasureSizesStream measures each path once and reports every original index
// serially as measurements finish. Cancellation leaves unfinished indices alone.
func MeasureSizesStream(ctx context.Context, results []ScanResult, onMeasured func(SizeMeasurement)) {
	if onMeasured == nil {
		return
	}
	indices := make(map[string][]int)
	for i := range results {
		if ctx.Err() != nil {
			return
		}
		path := absolutePath(results[i].Path)
		indices[path] = append(indices[path], i)
	}

	type measurement struct {
		indices []int
		size    int64
		count   int64
	}
	limit := min(len(indices), 4, max(1, runtime.GOMAXPROCS(0)/4))
	runWorkers(ctx, limit, maps.Keys(indices), func(path string) measurement {
		size, count := measureDirectory(ctx, path)
		return measurement{indices[path], size, count}
	}, func(m measurement) {
		for _, i := range m.indices {
			if ctx.Err() != nil {
				return
			}
			onMeasured(SizeMeasurement{Index: i, SizeBytes: m.size, FileCount: m.count})
		}
	})
}

func measureDirectory(ctx context.Context, path string) (int64, int64) {
	root, err := os.Lstat(path)
	if err != nil || !root.IsDir() {
		return 0, 0
	}

	// Match du's disk usage for sparse files and hard links. Each non-directory
	// entry contributes to the file count, but shared blocks count only once.
	type fileID struct {
		device uint64
		inode  uint64
	}
	links := make(map[fileID]bool)
	var size, count int64
	account := func(info os.FileInfo) {
		stat := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() {
			count++
			if stat.Nlink > 1 {
				id := fileID{uint64(stat.Dev), stat.Ino}
				if links[id] {
					return
				}
				links[id] = true
			}
		}
		size += stat.Blocks * 512
	}

	account(root)
	pending := []string{path}
	for len(pending) > 0 && ctx.Err() == nil {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		_ = readDir(ctx, dir, func(entry os.DirEntry) {
			info, err := entry.Info()
			if err != nil {
				return
			}
			account(info)
			if info.IsDir() {
				pending = append(pending, filepath.Join(dir, entry.Name()))
			}
		})
	}
	return size, count
}
