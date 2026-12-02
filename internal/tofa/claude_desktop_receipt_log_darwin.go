package tofa

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

// Recovery may run after the launcher dies. Bind its single lifecycle record to
// the private log inode opened by this launch, including after pathname reuse.
type claudeRecoveryLog struct {
	Path, Model string
	Device      int32
	Inode       uint64
}

var claudeSessionLogName = regexp.MustCompile(`^session-[0-9]+\.jsonl$`)

func validClaudeLogPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && claudeSessionLogName.MatchString(filepath.Base(path)) && filepath.Base(filepath.Dir(path)) == "claude-desktop" && filepath.Base(filepath.Dir(filepath.Dir(path))) == "diagnostics"
}
func (p *claudeDesktopProfile) SetDiagnosticLog(file *os.File, model string) error {
	if file == nil || !validClaudeLogPath(file.Name()) || !validText(model, 512) {
		return errors.New("invalid Claude Desktop recovery log")
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return errors.New("Claude Desktop recovery requires a private diagnostics file")
	}
	p.log = &claudeRecoveryLog{file.Name(), model, stat.Dev, stat.Ino}
	return nil
}
func (l *claudeRecoveryLog) record(phase string) error {
	if l == nil {
		return nil
	}
	if !validClaudeLogPath(l.Path) || !validText(l.Model, 512) {
		return errors.New("invalid diagnostics reference in recovery receipt")
	}
	fd, err := syscall.Open(l.Path, syscall.O_WRONLY|syscall.O_APPEND|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return errors.New("could not reopen Claude Desktop recovery diagnostics")
	}
	file := os.NewFile(uintptr(fd), "recovery diagnostic")
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 || stat.Dev != l.Device || stat.Ino != l.Inode {
		return errors.New("Claude Desktop recovery diagnostics ownership changed")
	}
	if info.Size() > 2<<20 {
		return errors.New("Claude Desktop recovery diagnostics full")
	}
	return json.NewEncoder(file).Encode(map[string]string{"utc": time.Now().UTC().Format(time.RFC3339Nano), "event": "lifecycle", "phase": phase, "model": l.Model, "slot": claudeSlot})
}
