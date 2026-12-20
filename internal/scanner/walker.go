package scanner

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/ryanwersal/nepenthe/internal/tmutil"
)

// Scan checks each directory once. OnFound receives matches serially in
// completion order, while the returned slice is sorted by path.
func Scan(ctx context.Context, opts Options) ([]ScanResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fixed, err := fixedPaths()
	if err != nil {
		return nil, err
	}
	fixed[CategoryCustom] = opts.CustomPaths
	candidates := func(yield func(ScanResult) bool) {
		seen := make(map[string]bool)
		for _, cat := range AllCategories {
			if cat != CategoryCustom && !slices.Contains(opts.Categories, cat) {
				continue
			}
			for _, rule := range fixed[cat] {
				if ctx.Err() != nil {
					return
				}
				path := absolutePath(rule.Path)
				if path == "" || seen[path] {
					continue
				}
				seen[path] = true
				if !yield(ScanResult{Path: path, Category: cat, Ecosystem: rule.Ecosystem, Type: "sticky"}) {
					return
				}
			}
		}
		if slices.Contains(opts.Categories, CategoryDependencies) {
			walkSentinels(ctx, opts.Roots, func(r ScanResult) bool {
				return seen[r.Path] || yield(r)
			})
		}
	}
	var results []ScanResult
	limit := min(8, max(2, runtime.GOMAXPROCS(0)/2))
	runWorkers(ctx, limit, candidates, func(r ScanResult) ScanResult {
		info, err := os.Lstat(r.Path)
		if err != nil || !info.IsDir() {
			return ScanResult{}
		}
		excluded, err := tmutil.IsExcluded(ctx, r.Path)
		if err != nil {
			// An unknown status must not become a candidate for automatic exclusion.
			if ctx.Err() == nil {
				slog.Warn("checking exclusion", "path", r.Path, "err", err)
			}
			return ScanResult{}
		}
		r.IsExcluded = excluded
		return r
	}, func(r ScanResult) {
		if r.Path == "" {
			return
		}
		results = append(results, r)
		if opts.OnFound != nil {
			opts.OnFound(r)
		}
	})
	slices.SortFunc(results, func(a, b ScanResult) int { return strings.Compare(a.Path, b.Path) })
	return results, ctx.Err()
}

func walkSentinels(ctx context.Context, rootsToScan []string, yield func(ScanResult) bool) {
	sentinels := make(map[string]bool)
	targets := make(map[string]bool)
	for _, rule := range sentinelRules {
		targets[rule.Directory] = true
		for _, name := range rule.Sentinels {
			sentinels[name] = true
		}
	}

	// Start only at outermost roots so a nested root cannot bypass pruning.
	roots := make(map[string]bool)
	for _, root := range rootsToScan {
		if ctx.Err() != nil {
			return
		}
		if path := absolutePath(root); path != "" {
			roots[path] = true
		}
	}
	var pending []string
nextRoot:
	for path := range roots {
		for dir := path; dir != "/"; {
			parent := filepath.Dir(dir)
			if pruneDirs[filepath.Base(dir)] || roots[parent] {
				continue nextRoot
			}
			dir = parent
		}
		pending = append(pending, path)
	}

	for len(pending) > 0 && ctx.Err() == nil {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		files := make(map[string]bool)
		dirs := make(map[string]bool)
		err := readDir(ctx, dir, func(entry os.DirEntry) {
			name := entry.Name()
			if entry.IsDir() {
				switch {
				case targets[name]:
					dirs[name] = true
				case !pruneDirs[name]:
					pending = append(pending, filepath.Join(dir, name))
				}
			} else if entry.Type().IsRegular() && sentinels[name] {
				files[name] = true
			}
		})
		if err != nil || len(dirs) == 0 {
			continue
		}

		// Match only real sibling entries, in rule order, even on filesystems
		// where looking up a different spelling would resolve to the same path.
		for _, rule := range sentinelRules {
			if !dirs[rule.Directory] {
				continue
			}
			for _, name := range rule.Sentinels {
				if files[name] {
					if !yield(ScanResult{
						Path:      filepath.Join(dir, rule.Directory),
						Ecosystem: rule.Ecosystem,
						Category:  CategoryDependencies,
						Type:      "sticky",
					}) {
						return
					}
					delete(dirs, rule.Directory)
					break
				}
			}
		}
		// Unmatched names like build and dist can contain real projects.
		for name := range dirs {
			if !pruneDirs[name] {
				pending = append(pending, filepath.Join(dir, name))
			}
		}
	}
}

func absolutePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return abs
}

func readDir(ctx context.Context, dir string, visit func(os.DirEntry)) error {
	// A queued directory may have been replaced by a link since discovery.
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	for ctx.Err() == nil {
		entries, err := f.ReadDir(128)
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			visit(entry)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
