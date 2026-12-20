package cmd

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/ryanwersal/nepenthe/internal/state"
	"golang.org/x/sync/errgroup"
)

// Each worker records its outcome at its own index. Always wait for running
// operations so their successes can be saved even after cancellation.
func (c *cli) mutate(ctx context.Context, count int, change func(int) error) (int, error) {
	var group errgroup.Group
	group.SetLimit(16)
	var failed atomic.Int64
	for i := range count {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			err := change(i)
			if err != nil && ctx.Err() == nil {
				failed.Add(1)
				c.log.Warn("exclusion change failed", "err", err)
			}
			return err
		})
	}
	err := group.Wait()
	n := int(failed.Load())
	if n == 0 {
		return 0, ctx.Err()
	}
	return n, errors.Join(fmt.Errorf("%d exclusion changes failed: %w", n, err), ctx.Err())
}

func saveChanges(st state.State, changed int, changeErr error) error {
	if changed > 0 {
		if err := state.Save(st); err != nil {
			return errors.Join(changeErr, fmt.Errorf("saving state after %d changes: %w", changed, err))
		}
	}
	return changeErr
}
