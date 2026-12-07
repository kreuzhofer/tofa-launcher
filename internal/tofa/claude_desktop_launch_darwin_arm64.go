package tofa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

var claudeDesktopOpen = "/usr/bin/open"

// Ask Launch Services which installed bundle it will use. Check the current
// archive for the profile keys exercised by #31, including after app updates.
func claudeDesktopBundle(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	const script = "ObjC.import('AppKit'); const url=$.NSWorkspace.sharedWorkspace.URLForApplicationWithBundleIdentifier('com.anthropic.claudefordesktop'); url.isNil() ? '' : ObjC.unwrap(url.path)"
	raw, err := exec.CommandContext(ctx, claudeDesktopOSAScript, "-l", "JavaScript", "-e", script).Output()
	if err != nil {
		return "", errors.New("could not locate Claude Desktop with macOS Launch Services")
	}
	path := strings.TrimSpace(string(raw))
	if !filepath.IsAbs(path) {
		return "", errors.New("install Claude Desktop on this Mac")
	}
	archive, err := os.Open(filepath.Join(path, "Contents/Resources/app.asar"))
	if err != nil {
		return "", errors.New("Claude Desktop is missing its application archive")
	}
	defer archive.Close()
	keys := []string{"inferenceGatewayBaseUrl", "inferenceModels", "labelOverride", "deploymentMode"}
	block := make([]byte, 128*1024)
	carry := 0
	for len(keys) > 0 {
		n, err := archive.Read(block[carry:])
		window := block[:carry+n]
		remaining := keys[:0]
		for _, key := range keys {
			if !bytes.Contains(window, []byte(key)) {
				remaining = append(remaining, key)
			}
		}
		keys = remaining
		if len(keys) == 0 {
			break
		}
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("Claude Desktop is missing gateway profile support for %s", keys[0])
		}
		if err != nil {
			return "", errors.New("could not inspect Claude Desktop gateway compatibility")
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// All profile keys fit in the overlap at a buffer boundary.
		carry = copy(block, window[max(0, len(window)-32):])
	}
	return path, nil
}

func (a *App) launchClaudeDesktop(ctx context.Context, s Store, args []string) (result error) {
	opts := flags("launch claude-desktop")
	model, project, err := parseClaudeSelection(opts, args)
	if err != nil {
		return err
	}
	if opts.NArg() != 0 {
		return errors.New("use tofa launch claude-desktop [--model ID]")
	}
	terminal := term.IsTerminal(int(os.Stdin.Fd()))
	log, err := openClaudeDesktopDiagnostics(s)
	if err != nil {
		return err
	}
	defer log.Close()
	var admitted string
	phase := "startup"
	step := func(next string) error {
		phase = next
		return recordClaudeDesktopPhase(log, phase, admitted)
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, recordClaudeDesktopPhase(log, phase+"_failed", admitted))
		}
	}()
	if err = step("startup"); err != nil {
		return err
	}
	if model == "" && !terminal {
		return errors.New("noninteractive Claude Desktop launch requires --model ID")
	}
	bundle, err := claudeDesktopBundle(ctx)
	if err != nil {
		return err
	}
	if err = checkClaudeDesktopPolicy(); err != nil {
		return err
	}
	if err = step("selection"); err != nil {
		return err
	}
	if err = a.onboard(ctx, s, project); err != nil {
		return err
	}
	conf, key, err := s.Credentials()
	if err != nil {
		return err
	}
	if project != "" {
		conf.ProjectID = project
	}
	models, err := a.models(conf.ProjectID, key)
	if err != nil {
		return err
	}
	inventory, err := resolveModelInventory(ctx, models, "claude-desktop", "relay", "")
	if err != nil {
		return err
	}
	if model == "" {
		model, err = a.pickMainModel(ctx, inventory.choices, "Experimental Claude Desktop", "Token Factory", "selected main model")
		if err != nil {
			return err
		}
	}
	_, err = inventory.require("Claude", model)
	if err != nil {
		return err
	}
	admitted = model
	if err = step("restart_handoff"); err != nil {
		return err
	}
	running, err := claudeDesktopRunning()
	if err != nil {
		return err
	}
	if running {
		if !terminal {
			return errors.New("save your work and quit Claude Desktop before a noninteractive launch")
		}
		reply, err := a.ask("Save your work. Restart Claude Desktop with "+admitted+" on Token Factory? [y/N]", false)
		if err != nil {
			return err
		}
		if !strings.EqualFold(reply, "y") && !strings.EqualFold(reply, "yes") {
			return errors.New("Claude Desktop launch cancelled")
		}
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	profile, err := acquireClaudeDesktopProfile()
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, profile.Close()) }()
	if err = profile.SetDiagnosticLog(log, admitted); err != nil {
		return err
	}
	if err = step("gateway_start"); err != nil {
		return err
	}
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = Endpoint
	}
	relay, err := prepareClaudeRelay()
	if err != nil {
		return err
	}
	defer relay.Close()
	gateway, err := relay.Start(ctx, endpoint, conf.ProjectID, key, model, inventory, log, profile.dir)
	if err != nil {
		return err
	}
	defer gateway.Close()
	if err = step("activation"); err != nil {
		return err
	}
	if running {
		// Reject an invalid plan before quitting. Activate plans again after
		// Desktop has finished its shutdown writes.
		if _, _, err = profile.plan(gateway.URL, gateway.Token, admitted); err != nil {
			return err
		}
		if err = quitClaudeDesktop(); err != nil {
			return err
		}
	}
	if err = profile.Activate(gateway.URL, gateway.Token, admitted); err != nil {
		return err
	}
	if err = profile.Verify(); err != nil {
		return err
	}
	if err = step("desktop_start"); err != nil {
		return err
	}
	return a.runClaudeDesktop(gateway, profile, bundle, log.Name(), admitted, step)
}

func (a *App) runClaudeDesktop(gateway *claudeRelaySession, profile *claudeDesktopProfile, bundle, logName, model string, step func(string) error) error {
	ctx, cancel := context.WithCancel(gateway.Context)
	defer cancel()
	cmd := exec.CommandContext(ctx, claudeDesktopOpen, "-W", "-a", bundle)
	if err := cmd.Start(); err != nil {
		return errors.New("could not open Claude Desktop")
	}
	exited := make(chan struct{})
	var openErr error
	go func() { openErr = cmd.Wait(); close(exited) }()
	defer func() { cancel(); <-exited }()
	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	for {
		running, err := claudeDesktopRunning()
		if err != nil {
			return err
		}
		if running {
			break
		}
		select {
		case <-exited:
			return errors.New("Claude Desktop quit or refused startup")
		case <-ctx.Done():
			return errors.New("Claude Desktop launch interrupted")
		case <-timeout.C:
			return errors.New("timed out waiting for Claude Desktop startup")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if err := profile.Verify(); err != nil {
		return err
	}
	if err := gateway.Activate(); err != nil {
		return err
	}
	if err := step("active"); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Claude Desktop gateway ready · %s (Token Factory) · diagnostics: %s\nQuit Claude Desktop to restore your previous deployment.\n", model, logName)
	select {
	case <-exited:
		if openErr != nil {
			return errors.New("Claude Desktop session interrupted")
		}
		return nil
	case <-ctx.Done():
		return errors.New("Claude Desktop launcher or gateway stopped")
	}
}
