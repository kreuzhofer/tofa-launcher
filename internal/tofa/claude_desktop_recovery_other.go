//go:build !darwin

package tofa

import "errors"

func claudeDesktopRecovery(args []string) error {
	return errors.New("Claude Desktop recovery requires macOS")
}
