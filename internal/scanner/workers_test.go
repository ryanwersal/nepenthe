package scanner

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestRunWorkersBoundsAndJoinsCanceledWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const limit = 3
		var started, finished atomic.Int32
		done := false
		go func() {
			runWorkers(ctx, limit, slices.Values(make([]int, 100)), func(i int) int {
				started.Add(1)
				<-ctx.Done()
				finished.Add(1)
				return i
			}, func(int) { t.Error("delivered a canceled result") })
			done = true
		}()
		synctest.Wait()
		if started.Load() != limit || done {
			t.Errorf("started %d jobs with limit %d, done = %v", started.Load(), limit, done)
		}
		cancel()
		synctest.Wait()
		if !done || started.Load() != limit || finished.Load() != limit {
			t.Errorf("started %d, finished %d, done = %v", started.Load(), finished.Load(), done)
		}
	})
}
