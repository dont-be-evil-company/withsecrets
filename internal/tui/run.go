package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

func Run(ctx context.Context, files []string) error {
	m, err := New(ctx, files)
	if err != nil {
		return err
	}

	_, err = tea.NewProgram(m).Run()
	return err
}
