//go:build !darwin || !arm64

package tofa

import (
	"context"
	"errors"
)

func (a *App) launchClaudeDesktop(ctx context.Context, s Store, args []string) error {
	return errors.New("experimental Claude Desktop requires macOS arm64")
}
