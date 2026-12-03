package tofa

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A random per-launch filename correlates the lifecycle and gateway events.
// Request details stop after 1 MiB, leaving room for the restoration outcome.
func openClaudeDesktopDiagnostics(store Store) (*os.File, error) {
	dir := filepath.Join(store.Dir, "diagnostics", "claude-desktop")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	for _, path := range []string{filepath.Dir(dir), dir} {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return nil, errors.New("Claude Desktop diagnostics require launcher-owned directories")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var logs []os.FileInfo
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "session-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		logs = append(logs, info)
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].ModTime().Before(logs[j].ModTime()) })
	remaining := len(logs)
	for _, info := range logs {
		if remaining < 12 {
			break
		}
		path := filepath.Join(dir, info.Name())
		old, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if os.IsNotExist(err) {
			remaining--
			continue
		}
		if err != nil {
			return nil, err
		}
		// A second launcher can be rejected while the first is still logging.
		// Leave the active launch's diagnostic available for independent recovery.
		err = syscall.Flock(int(old.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			old.Close()
			continue
		}
		if err == nil {
			err = os.Remove(path)
		}
		old.Close()
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		remaining--
	}
	file, err := os.CreateTemp(dir, "session-*.jsonl")
	if err != nil {
		return nil, err
	}
	// The relay and independent recovery process can append through separate
	// file descriptions. Keep launcher writes atomic with respect to both.
	if _, err = unix.FcntlInt(file.Fd(), unix.F_SETFL, unix.O_APPEND); err == nil {
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_SH)
	}
	if err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, err
	}
	return file, nil
}

// phase is a launcher-defined lifecycle step. Never pass raw errors or paths.
func recordClaudeDesktopPhase(log *os.File, phase, model string) error {
	if err := json.NewEncoder(log).Encode(map[string]string{"utc": time.Now().UTC().Format(time.RFC3339Nano), "event": "lifecycle", "phase": phase, "model": model, "slot": claudeDesktopSlot}); err != nil {
		return fmt.Errorf("write Claude Desktop lifecycle diagnostic: %w", err)
	}
	return nil
}
