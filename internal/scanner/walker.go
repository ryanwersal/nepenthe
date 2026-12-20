package scanner

import (
	"context"
	"io"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/ryanwersal/nepenthe/internal/tmutil"
)

func ScanSentinelRules(ctx context.Context, opts WalkOptions) []ScanResult {
	if len(opts.Rules) == 0 || len(opts.Roots) == 0 {
		return nil
	}
	return scanPaths(ctx, func(yield func(ScanResult) bool) {
		walkSentinels(ctx, opts, yield)
	}, opts.OnFound)
}

func walkSentinels(ctx context.Context, opts WalkOptions, yield func(ScanResult) bool) {
	sentinels := make(map[string]bool)
	targets := make(map[string]bool)
	for _, rule := range opts.Rules {
		targets[rule.Directory] = true
		for _, name := range rule.Sentinels {
			sentinels[name] = true
		}
	}

	// Treat explicit roots as traversal boundaries so overlapping roots don't
	// require keeping a visited set for the entire filesystem.
	roots := make(map[string]bool)
	var pending []string
	for _, root := range opts.Roots {
		if ctx.Err() != nil {
			return
		}
		path := absolutePath(root)
		if path != "" && !roots[path] {
			roots[path] = true
			pending = append(pending, path)
		}
	}

	for len(pending) > 0 && ctx.Err() == nil {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		files := make(map[string]bool)
		dirs := make(map[string]bool)
		err := readDir(ctx, dir, func(entry os.DirEntry) {
			name := entry.Name()
			if entry.IsDir() {
				if targets[name] {
					dirs[name] = true
				}
				if !PruneDirs[name] {
					child := filepath.Join(dir, name)
					if !roots[child] {
						pending = append(pending, child)
					}
				}
			} else if entry.Type().IsRegular() && sentinels[name] {
				files[name] = true
			}
		})
		if err != nil || len(files) == 0 || len(dirs) == 0 {
			continue
		}

		// Match only real sibling entries, in rule order, even on filesystems
		// where looking up a different spelling would resolve to the same path.
		for _, rule := range opts.Rules {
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
	}
}

func ScanFixedPaths(ctx context.Context, enabledCategories []Category, customPaths []FixedPathRule) ([]ScanResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	categories, err := FixedPathCategories()
	if err != nil {
		return nil, err
	}
	results := scanPaths(ctx, func(yield func(ScanResult) bool) {
		seen := make(map[string]bool)
		visit := func(rules []FixedPathRule) bool {
			for _, rule := range rules {
				if ctx.Err() != nil {
					return false
				}
				path := absolutePath(rule.Path)
				if path == "" || seen[path] {
					continue
				}
				seen[path] = true
				if !yield(ScanResult{
					Path:      path,
					Ecosystem: rule.Ecosystem,
					Category:  rule.Category,
					Type:      "sticky",
				}) {
					return false
				}
			}
			return true
		}
		for _, category := range enabledCategories {
			if !visit(categories[category]) {
				return
			}
		}
		visit(customPaths)
	}, nil)
	return results, ctx.Err()
}

func scanPaths(ctx context.Context, candidates iter.Seq[ScanResult], onFound func(ScanResult)) []ScanResult {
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
		if onFound != nil {
			onFound(r)
		}
	})
	slices.SortFunc(results, func(a, b ScanResult) int { return strings.Compare(a.Path, b.Path) })
	return results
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
