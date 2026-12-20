package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/ryanwersal/nepenthe/internal/state"
	"github.com/ryanwersal/nepenthe/internal/tmutil"
	"github.com/spf13/cobra"
)

func (c *cli) resetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Remove all exclusions tracked by Nepenthe",
		Args:  cobra.NoArgs,
		RunE:  c.runReset,
	}
	cmd.Flags().BoolVar(&c.resetDryRun, "dry-run", false, "Preview only")
	cmd.Flags().BoolVarP(&c.resetForce, "force", "f", false, "Skip confirmation prompt")
	return cmd
}

func (c *cli) runReset(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	if err := tmutil.AssertAvailable(); err != nil {
		return err
	}
	if !c.resetDryRun {
		unlock, err := state.Lock()
		if err != nil {
			return fmt.Errorf("locking state: %w", err)
		}
		defer unlock()
	}
	st, err := state.Load()
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	w := bufio.NewWriter(cmd.OutOrStdout())
	if len(st.Exclusions) == 0 {
		_, _ = fmt.Fprintln(w, "No exclusions tracked by Nepenthe.")
		return w.Flush()
	}

	_, _ = fmt.Fprintf(w, "Exclusions to remove (%d):\n", len(st.Exclusions))
	for _, e := range st.Exclusions {
		_, _ = fmt.Fprintf(w, "  %q\n", e.Path)
	}
	if !c.resetDryRun && !c.resetForce {
		_, _ = fmt.Fprintf(w, "\nRemove %d exclusions? [y/N] ", len(st.Exclusions))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if c.resetDryRun {
		return ctx.Err()
	}
	if !c.resetForce {
		ok, err := confirmReset(ctx, cmd.InOrStdin())
		if err != nil {
			return fmt.Errorf("confirming reset: %w", err)
		}
		if !ok {
			_, _ = fmt.Fprintln(w, "Cancelled.")
			return w.Flush()
		}
	}

	type outcome struct{ removed, stale bool }
	outcomes := make([]outcome, len(st.Exclusions))
	failed, err := c.mutate(ctx, len(st.Exclusions), func(i int) error {
		path := st.Exclusions[i].Path
		if err := tmutil.RemoveExclusion(ctx, path); errors.Is(err, fs.ErrNotExist) {
			outcomes[i].stale = true
			return nil
		} else if err != nil {
			return fmt.Errorf("removing exclusion for %q: %w", path, err)
		}
		outcomes[i].removed = true
		return nil
	})

	var removed, stale int
	kept := st.Exclusions[:0]
	for i, result := range outcomes {
		switch {
		case result.removed:
			removed++
		case result.stale:
			stale++
		default:
			kept = append(kept, st.Exclusions[i])
		}
	}
	st.Exclusions = kept
	err = saveChanges(st, removed+stale, err)

	_, _ = fmt.Fprintf(w, "Removed %d exclusions", removed)
	if stale > 0 {
		_, _ = fmt.Fprintf(w, ", %d stale", stale)
	}
	if failed > 0 {
		_, _ = fmt.Fprintf(w, ", %d failed", failed)
	}
	_, _ = fmt.Fprintln(w)
	return errors.Join(err, w.Flush())
}

func confirmReset(ctx context.Context, in io.Reader) (bool, error) {
	type response struct {
		line string
		err  error
	}
	reply := make(chan response, 1)
	go func() {
		line, err := bufio.NewReader(in).ReadSlice('\n')
		reply <- response{strings.TrimSpace(string(line)), err}
	}()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case r := <-reply:
		if errors.Is(r.err, io.EOF) {
			return false, nil
		}
		if r.err != nil {
			return false, r.err
		}
		return strings.EqualFold(r.line, "y") || strings.EqualFold(r.line, "yes"), ctx.Err()
	}
}
