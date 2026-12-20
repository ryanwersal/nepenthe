package scanner

import (
	"context"
	"iter"
	"sync"
)

// runWorkers applies backpressure to discovery and delivers results serially.
// The caller owns the callbacks and waits for both discovery and workers to exit.
func runWorkers[T, R any](ctx context.Context, limit int, jobs iter.Seq[T], work func(T) R, receive func(R)) {
	if ctx.Err() != nil || limit == 0 {
		return
	}

	in := make(chan T)
	out := make(chan R)
	var workers sync.WaitGroup
	for range limit {
		workers.Go(func() {
			for job := range in {
				if ctx.Err() != nil {
					return
				}
				out <- work(job)
			}
		})
	}

	go func() {
		jobs(func(job T) bool {
			select {
			case in <- job:
				return true
			case <-ctx.Done():
				return false
			}
		})
		close(in)
		workers.Wait()
		close(out)
	}()

	for result := range out {
		if ctx.Err() == nil {
			receive(result)
		}
	}
}
