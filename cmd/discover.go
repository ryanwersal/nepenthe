package cmd

import (
	"context"
	"time"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/scanner"
)

func (c *cli) discover(ctx context.Context, cfg config.Config) ([]scanner.ScanResult, error) {
	start := time.Now()
	c.log.Info("scan started", "roots", len(cfg.Roots), "categories", cfg.EnabledCategories)
	results, err := scanner.Scan(ctx, cfg.ScanOptions())
	if err != nil {
		return nil, err
	}
	for _, r := range results {
		c.log.Debug("scan match", "path", r.Path, "ecosystem", r.Ecosystem)
	}
	c.log.Info("scan complete", "found", len(results), "elapsed", time.Since(start))
	return results, nil
}
