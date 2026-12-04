package tofa

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/term"
)

// PrepareLogin lets SecurityAgent unlock the default user keychain before
// TOFA prompts for the API key. The Keychain password stays with macOS.
func (NativeVault) PrepareLogin(ctx context.Context) error {
	var console syscall.Stat_t
	owner := syscall.Stat("/dev/console", &console) == nil && int(console.Uid) == os.Getuid()
	return prepareMacLogin(ctx, "/usr/bin/security", term.IsTerminal(int(os.Stdin.Fd())), owner)
}

func prepareMacLogin(ctx context.Context, security string, terminal, consoleOwner bool) error {
	if !terminal || !consoleOwner || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_CLIENT") != "" || os.Getenv("SSH_TTY") != "" {
		return nil
	}
	err := exec.CommandContext(ctx, security, "unlock-keychain", "-u").Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Preserve the fresh-login availability probe's absent-helper handling.
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return errors.New("macOS Keychain unlock was cancelled or unavailable; run security unlock-keychain in your terminal and retry")
}
