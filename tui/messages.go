package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

// A job identifies one request across value copies of the Bubble Tea model.
type job[T any] struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func newJob[T any](parent context.Context) *job[T] {
	ctx, cancel := context.WithCancel(parent)
	return &job[T]{ctx: ctx, cancel: cancel}
}

type jobMsg[T any] struct {
	source *job[T]
	value  T
	err    error
	next   tea.Cmd // nil on completion
}

func (msg jobMsg[T]) current(active *job[T]) bool {
	return active != nil && active == msg.source && active.ctx.Err() == nil
}

func (j *job[T]) run(work func(context.Context) (T, error)) tea.Cmd {
	return func() tea.Msg {
		if j.ctx.Err() != nil {
			return nil
		}
		value, err := work(j.ctx)
		return jobMsg[T]{source: j, value: value, err: err}
	}
}

// Deliver completion through the same reader as progress. Closing events
// publishes the producer's error after all buffered updates have drained.
func (j *job[T]) stream(work func(context.Context, func(T)) error) tea.Cmd {
	events := make(chan T, 64)
	var err error
	produce := func() tea.Msg {
		defer close(events)
		if j.ctx.Err() == nil {
			err = work(j.ctx, func(value T) {
				select {
				case events <- value:
				case <-j.ctx.Done():
				}
			})
		}
		return nil
	}

	var next tea.Cmd
	next = func() tea.Msg {
		select {
		case <-j.ctx.Done():
			return nil
		case value, ok := <-events:
			if !ok {
				return jobMsg[T]{source: j, err: err}
			}
			return jobMsg[T]{source: j, value: value, next: next}
		}
	}
	return tea.Batch(produce, next)
}

type changeResult struct {
	index    int
	skipped  bool
	excluded bool
	err      error
}
