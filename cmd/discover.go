package cmd

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/scanner"
)

func (c *cli) discover(ctx context.Context, cfg config.Config) ([]scanner.ScanResult, error) {
	start := time.Now()
	c.log.Info("scan started", "roots", len(cfg.Roots), "categories", cfg.EnabledCategories)
	var results []scanner.ScanResult
	if config.CategoryEnabled(cfg, string(scanner.CategoryDependencies)) {
		results = scanner.ScanSentinelRules(ctx, scanner.WalkOptions{
			Roots: cfg.Roots,
			Rules: scanner.BuildSentinelRules(),
		})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	categories := make([]scanner.Category, len(cfg.EnabledCategories))
	for i, cat := range cfg.EnabledCategories {
		categories[i] = scanner.Category(cat)
	}
	custom := make([]scanner.FixedPathRule, len(cfg.CustomFixedPaths))
	for i, path := range cfg.CustomFixedPaths {
		custom[i] = scanner.FixedPathRule{
			Path:        path.Path,
			Ecosystem:   path.Ecosystem,
			Description: path.Description,
			Category:    scanner.CategoryCustom,
		}
	}
	fixed, err := scanner.ScanFixedPaths(ctx, categories, custom)
	if err != nil {
		return nil, fmt.Errorf("scanning fixed paths: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	results = append(results, fixed...)
	slices.SortFunc(results, func(a, b scanner.ScanResult) int {
		return cmp.Compare(a.Path, b.Path)
	})
	unique := results[:0]
	for _, r := range results {
		c.log.Debug("scan match", "path", r.Path, "ecosystem", r.Ecosystem)
		if len(unique) == 0 || unique[len(unique)-1].Path != r.Path {
			unique = append(unique, r)
			continue
		}
		// An overlapping custom path must not bypass category consent.
		prev := &unique[len(unique)-1]
		excluded := prev.IsExcluded || r.IsExcluded
		if prev.Category == scanner.CategoryCustom || prev.Category == scanner.CategoryDependencies {
			*prev = r
		}
		prev.IsExcluded = excluded
	}
	c.log.Info("scan complete", "found", len(unique), "elapsed", time.Since(start))
	return unique, nil
}
