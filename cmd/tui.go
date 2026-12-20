package cmd

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/ryanwersal/nepenthe/tui"
)

func runTUI(ctx context.Context) error {
	m, err := tui.New(ctx)
	if err != nil {
		return err
	}
	p := tea.NewProgram(m, tea.WithContext(ctx))
	finalModel, err := p.Run()
	m.Close()
	if err != nil {
		return errors.Join(err, m.Err())
	}
	if fm, ok := finalModel.(tui.Model); ok {
		return fm.Err()
	}
	return nil
}
