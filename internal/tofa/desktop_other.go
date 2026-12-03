//go:build !darwin

package tofa

import (
	"context"
	"errors"
)

func validateDesktopPlatform(context.Context) error {
	return errors.New("codex-desktop requires macOS 26.6.2 or newer on arm64; use launch codex on other platforms")
}

func evaluationDesktopPreflight(context.Context, string) error {
	return errors.New("Desktop evaluation requires macOS arm64")
}

func (a *App) launchDesktop(context.Context, Store, []string) error {
	return errors.New("experimental codex-desktop requires the tested macOS arm64 application; use launch codex for the CLI")
}

func runDesktopBridge([]string) error {
	return errors.New("desktop engine bridge requires macOS")
}

func (a *App) desktopLifecycle(context.Context, []string) error {
	return errors.New("desktop installed lifecycle requires macOS")
}

func (a *App) desktopQualification(context.Context, Store, []string) error {
	return errors.New("Desktop qualification requires macOS")
}

func (a *App) desktopCompatibility(context.Context, []string) error {
	return errors.New("Desktop compatibility requires macOS arm64")
}
