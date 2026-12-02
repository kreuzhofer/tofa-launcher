package tofa

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The compiled fixture substitutes a synthetic inventory and policy responder.
var claudeDesktopOSAScript = "/usr/bin/osascript"

func claudeNativeBool(script string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, claudeDesktopOSAScript, "-l", "JavaScript", "-e", script).Output()
	if err != nil {
		return false, errors.New("could not inspect or control Claude Desktop on macOS")
	}
	switch strings.TrimSpace(string(raw)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, errors.New("unrecognized Claude Desktop inventory response")
}

const claudeAppsJS = "ObjC.import('AppKit'); const apps=$.NSRunningApplication.runningApplicationsWithBundleIdentifier('com.anthropic.claudefordesktop'); "

func claudeDesktopRunning() (bool, error) { return claudeNativeBool(claudeAppsJS + "apps.count > 0") }
func quitClaudeDesktop() error {
	running, err := claudeDesktopRunning()
	if err != nil || !running {
		return err
	}
	refused, err := claudeNativeBool(claudeAppsJS + "let refused=false; for(let i=0;i<apps.count;i++){if (!apps.objectAtIndex(i).terminate) refused=true} refused")
	if err != nil {
		return err
	}
	if refused {
		return errors.New("Claude Desktop declined to quit; save your work and quit Claude Desktop")
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		running, err = claudeDesktopRunning()
		if err != nil || !running {
			return err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errors.New("Claude Desktop is still running; save your work and quit Claude Desktop")
}
func checkClaudeDesktopPolicy() error {
	// Desktop reads the current user's and device's managed preference domains.
	// Refuse the managed domain even when its inference settings cannot be read.
	const script = `ObjC.import('Foundation');
 const domain='com.anthropic.claudefordesktop';
 const files=$.NSFileManager.defaultManager;
 const user=ObjC.unwrap($.NSUserName());
 const managed='/Library/Managed Preferences/';
 const keys=$.NSUserDefaults.standardUserDefaults.persistentDomainForName(domain);
 const dict=keys.isNil() ? {} : ObjC.deepUnwrap(keys);
 const forced=Object.keys(dict).some(k=>$.NSUserDefaults.standardUserDefaults.objectIsForcedForKeyInDomain(k,domain));
 forced || files.fileExistsAtPath(managed+domain+'.plist') || files.fileExistsAtPath(managed+user+'/'+domain+'.plist')`
	managed, err := claudeNativeBool(script)
	if err != nil {
		return err
	}
	if managed {
		return errors.New("Claude Desktop managed policy controls this deployment; contact your administrator")
	}
	return nil
}
func claudeLaunchAgent() ([]byte, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	var escaped bytes.Buffer
	if err = xml.EscapeText(&escaped, []byte(executable)); err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>recover</string><string>claude-desktop</string></array>
<key>RunAtLoad</key><true/></dict></plist>
`, claudeRecoveryAgent, escaped.String())), nil
}
func startClaudeWatch(id string) (*os.File, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer read.Close()
	cmd := exec.Command(executable, "__claude-desktop-watch", id)
	cmd.Stdin = read
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		write.Close()
		return nil, err
	}
	go cmd.Wait()
	return write, nil
}
func claudeDesktopRecovery(args []string) error {
	id := ""
	if len(args) == 2 && args[0] == "__claude-desktop-watch" && claudeProfileID.MatchString(args[1]) {
		id = args[1]
		var done [1]byte
		n, err := os.Stdin.Read(done[:])
		if n == 1 && done[0] == 1 {
			return nil
		}
		if err != io.EOF {
			return errors.New("invalid Claude Desktop watchdog control pipe")
		}
	} else if len(args) != 2 || args[0] != "recover" || args[1] != "claude-desktop" {
		return errors.New("use tofa recover claude-desktop")
	}
	// A new launch can win the lease after the previous process dies. It
	// reconciles that receipt itself before installing its own deployment.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, err = os.Lstat(filepath.Join(home, "Library/Application Support/TOFA/claude-desktop-recovery/receipt.json")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	p, err := lockClaudeDesktopProfile()
	for deadline := time.Now().Add(time.Second); errors.Is(err, errClaudeDesktopOwned) && time.Now().Before(deadline); {
		time.Sleep(25 * time.Millisecond)
		p, err = lockClaudeDesktopProfile()
	}
	if err != nil {
		return err
	}
	defer p.lock.Close()
	return p.recover(id)
}
