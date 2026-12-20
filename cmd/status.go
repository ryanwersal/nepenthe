package cmd

import (
	"bufio"
	"fmt"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/format"
	"github.com/ryanwersal/nepenthe/internal/scanner"
	"github.com/ryanwersal/nepenthe/internal/state"
	"github.com/ryanwersal/nepenthe/internal/tmutil"
	"github.com/spf13/cobra"
)

func (c *cli) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show exclusion status dashboard",
		Args:  cobra.NoArgs,
		RunE:  c.runStatus,
	}
}

func (c *cli) runStatus(cmd *cobra.Command, args []string) error {
	if err := tmutil.AssertAvailable(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	st, err := state.Load()
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	results, err := c.discover(cmd.Context(), cfg)
	if err != nil {
		return err
	}
	tracked := make(map[string]bool, len(st.Exclusions))
	for _, e := range st.Exclusions {
		tracked[e.Path] = true
	}
	var byNepenthe, byOther, notExcluded []scanner.ScanResult
	for _, r := range results {
		switch {
		case !r.IsExcluded:
			notExcluded = append(notExcluded, r)
		case tracked[r.Path]:
			byNepenthe = append(byNepenthe, r)
		default:
			byOther = append(byOther, r)
		}
	}

	w := bufio.NewWriter(cmd.OutOrStdout())
	_, _ = fmt.Fprintf(w, "\nExcluded by Nepenthe:  %d directories\n", len(byNepenthe))
	_, _ = fmt.Fprintf(w, "Excluded by other:     %d directories\n", len(byOther))
	_, _ = fmt.Fprintf(w, "Not excluded:          %d directories\n", len(notExcluded))
	_, _ = fmt.Fprintf(w, "Total:                 %d directories found\n", len(results))

	printGroup := func(label string, entries []scanner.ScanResult) {
		if len(entries) == 0 {
			return
		}
		_, _ = fmt.Fprintf(w, "\n  %s:\n", label)
		for _, r := range entries {
			_, _ = fmt.Fprintf(w, "    %-20s %s\n", format.TerminalText(r.Ecosystem), format.TerminalText(r.Path))
		}
	}
	printGroup("Excluded by Nepenthe", byNepenthe)
	printGroup("Excluded by other", byOther)
	printGroup("Not excluded", notExcluded)
	return w.Flush()
}
