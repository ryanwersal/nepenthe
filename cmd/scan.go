package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/consent"
	"github.com/ryanwersal/nepenthe/internal/format"
	"github.com/ryanwersal/nepenthe/internal/scanner"
	"github.com/ryanwersal/nepenthe/internal/state"
	"github.com/ryanwersal/nepenthe/internal/tmutil"
	"github.com/spf13/cobra"
)

func (c *cli) scanCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Scan for excludable directories and apply exclusions",
		Args:  cobra.NoArgs,
		RunE:  c.runScan,
	}
	cmd.Flags().BoolVar(&c.scanDryRun, "dry-run", false, "Preview candidates without prompting or making changes")
	cmd.Flags().BoolVar(&c.scanSizes, "sizes", false, "Measure and display directory sizes (slower)")
	cmd.Flags().BoolVar(&c.scanAcceptConsents, "accept-consents", false, "Accept all categories for this scan without prompting")
	return cmd
}

func (c *cli) runScan(cmd *cobra.Command, args []string) error {
	start := time.Now()
	ctx := cmd.Context()
	if err := tmutil.AssertAvailable(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	results, err := c.discover(ctx, cfg)
	if err != nil {
		return err
	}

	found := len(results)
	results, err = c.candidates(ctx, results, cfg, cmd.OutOrStdout())
	if err != nil {
		return err
	}
	if c.scanSizes || c.scanDryRun {
		c.log.Info("measuring sizes")
		results = scanner.MeasureSizes(ctx, results)
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := printScanTable(cmd.OutOrStdout(), results); err != nil {
			return err
		}
	}
	if c.scanDryRun {
		return ctx.Err()
	}

	unlock, err := state.Lock()
	if err != nil {
		return fmt.Errorf("locking state: %w", err)
	}
	defer unlock()
	st, err := state.Load()
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	c.log.Info("applying exclusions", "count", len(results))
	added := make([]bool, len(results))
	failed, err := c.mutate(ctx, len(results), func(i int) error {
		r := results[i]
		// Discovery can race with other tools and doesn't report failed lookups.
		excluded, err := tmutil.IsExcluded(ctx, r.Path)
		if err != nil {
			return fmt.Errorf("checking exclusion for %q: %w", r.Path, err)
		}
		if excluded {
			return nil
		}
		if err := tmutil.AddExclusion(ctx, r.Path); err != nil {
			return fmt.Errorf("adding exclusion for %q: %w", r.Path, err)
		}
		added[i] = true
		c.log.Info("exclusion applied", "path", r.Path, "category", r.Category, "ecosystem", r.Ecosystem)
		return nil
	})

	applied := 0
	for i, r := range results {
		if added[i] {
			state.AddExclusion(&st, r.Path, string(r.Category), r.Type, r.Ecosystem)
			applied++
		}
	}
	c.log.Info("scan finished", "applied", applied, "failed", failed,
		"skipped", found-applied-failed, "elapsed", time.Since(start))
	return saveChanges(st, applied, err)
}

func (c *cli) candidates(ctx context.Context, results []scanner.ScanResult, cfg config.Config, w io.Writer) ([]scanner.ScanResult, error) {
	if cfg.Consent.Categories == nil {
		cfg.Consent.Categories = make(map[string]bool)
	}
	candidates := results[:0]
	for _, r := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.IsExcluded {
			continue
		}
		if !c.scanAcceptConsents && r.Category != scanner.CategoryDependencies && r.Category != scanner.CategoryCustom {
			category := string(r.Category)
			allowed, known := cfg.Consent.Categories[category]
			if !known && !c.scanDryRun {
				var err error
				allowed, err = consent.CheckCategoryConsent(ctx, category, cfg, w)
				if err != nil {
					return nil, fmt.Errorf("checking consent for %s: %w", category, err)
				}
				cfg.Consent.Categories[category] = allowed
			}
			if !allowed && (known || !c.scanDryRun) {
				continue
			}
		}
		candidates = append(candidates, r)
	}
	return candidates, ctx.Err()
}

func printScanTable(out io.Writer, results []scanner.ScanResult) error {
	if len(results) == 0 {
		_, err := fmt.Fprintln(out, "No directories found.")
		return err
	}
	w := bufio.NewWriter(out)
	_, _ = fmt.Fprintf(w, "%-50s %-24s %10s %10s\n", "Path", "Ecosystem", "Size", "Files")
	_, _ = fmt.Fprintln(w, strings.Repeat("─", 98))

	var totalSize, totalFiles int64
	for _, r := range results {
		path := []rune(format.TerminalText(r.Path))
		if len(path) > 48 {
			path = append([]rune("…"), path[len(path)-47:]...)
		}
		sizeStr, filesStr := "", ""
		if r.SizeBytes > 0 {
			sizeStr = format.Bytes(r.SizeBytes)
			totalSize += r.SizeBytes
		}
		if r.FileCount > 0 {
			filesStr = format.Count(r.FileCount)
			totalFiles += r.FileCount
		}
		_, _ = fmt.Fprintf(w, "%-50s %-24s %10s %10s\n", string(path), format.TerminalText(r.Ecosystem), sizeStr, filesStr)
	}

	_, _ = fmt.Fprintln(w, strings.Repeat("─", 98))
	_, _ = fmt.Fprintf(w, "Total: %d directories %44s %10s\n",
		len(results), format.Bytes(totalSize), format.Count(totalFiles))
	return w.Flush()
}
