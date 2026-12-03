package tofa

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Parent and watchdog hold the same exclusive profile lease. Keep one private
// write-ahead record so a fresh process can identify the inode actually removed
// from a public name, even if the launcher dies during its atomic rename.
var errClaudeConcurrentEdit = errors.New("concurrent edit")

type claudeFileStamp struct {
	// Empty only in journals written before access metadata was recorded.
	Access string `json:",omitempty"`
	Device int32
	Inode  uint64
	Mode   os.FileMode
	Digest [sha256.Size]byte
}
type claudeMutation struct {
	LaunchID      string
	Target        string
	Before, After *claudeFileStamp
}

// The displaced inode can have unchanged contents but a newer Finder tag or
// other extended attribute. Include each name and value in its journal stamp.
func claudeAttributeDigest(fd int) ([]byte, error) {
	size, err := unix.Flistxattr(fd, nil)
	if err != nil {
		return nil, err
	}
	names := make([]byte, size)
	if size != 0 {
		n, err := unix.Flistxattr(fd, names)
		if err != nil {
			return nil, err
		}
		names = names[:n]
	}
	attrs := strings.FieldsFunc(string(names), func(r rune) bool { return r == 0 })
	sort.Strings(attrs)
	hash := sha256.New()
	for _, name := range attrs {
		size, err := unix.Fgetxattr(fd, name, nil)
		if err != nil {
			return nil, err
		}
		if size > maxClaudeSettingsSize {
			return nil, errors.New("Claude Desktop extended attribute exceeds 16 MiB")
		}
		value := make([]byte, size)
		if size > 0 {
			n, err := unix.Fgetxattr(fd, name, value)
			if err != nil {
				return nil, err
			}
			value = value[:n]
		}
		fmt.Fprintf(hash, "%s%c%x", name, 0, sha256.Sum256(value))
	}
	return hash.Sum(nil), nil
}

func stampClaudeFile(path string) (*claudeFileStamp, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "Claude profile inode")
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 128<<20 {
		return nil, fmt.Errorf("unsafe Claude Desktop file %s", filepath.Base(path))
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return nil, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	stamp := &claudeFileStamp{Device: stat.Dev, Inode: stat.Ino, Mode: info.Mode().Perm()}
	// ls renders ACL entries after the file summary. Escape newlines in the
	// pathname so only actual ACL entries participate in this comparison.
	acl, err := exec.Command("/bin/ls", "-ldbne", path).Output()
	if err != nil {
		return nil, errors.New("could not read Claude Desktop access metadata")
	}
	_, entries, ok := bytes.Cut(acl, []byte("\n"))
	if !ok {
		return nil, errors.New("invalid Claude Desktop access metadata")
	}
	attrs, err := claudeAttributeDigest(fd)
	if err != nil {
		return nil, fmt.Errorf("could not inspect Claude Desktop extended attributes: %w", err)
	}
	stamp.Access = fmt.Sprintf("%d:%d:%o:%x:%x", stat.Uid, stat.Gid, stat.Mode, sha256.Sum256(entries), attrs)
	copy(stamp.Digest[:], hash.Sum(nil))
	return stamp, nil
}
func sameClaudeStamp(a, b *claudeFileStamp) bool {
	if a == nil || b == nil {
		return false
	}
	if a.Access == "" || b.Access == "" {
		// Older in-flight journals contain only the original stamp fields.
		return a.Device == b.Device && a.Inode == b.Inode && a.Mode == b.Mode && a.Digest == b.Digest
	}
	return *a == *b
}
func writeClaudeStage(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	return f.Sync()
}

// Clone the existing inode's metadata before replacing its contents. Darwin
// copies extended attributes and, with CLONE_ACL, the original ACL.
func replaceClaudeStage(src, stage string, data []byte) error {
	fd, err := unix.Open(src, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("expected a regular Claude Desktop file")
	}
	const cloneACL = 0x0004 // Darwin sys/clonefile.h
	if err := unix.Fclonefileat(fd, unix.AT_FDCWD, stage, cloneACL); err != nil {
		return fmt.Errorf("could not preserve Claude Desktop file metadata: %w", err)
	}
	f, err := os.OpenFile(stage, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}

func (p *claudeDesktopProfile) mutationDir() string { return filepath.Join(p.dir, "mutation") }
func (p *claudeDesktopProfile) appliedFile(id string, role int) string {
	return filepath.Join(p.dir, fmt.Sprintf("applied-%s-%d", id, role))
}

// Complete the ownership record while the displaced inode still proves exactly
// which write committed. A planned but unapplied selector belongs to its writer.
func (p *claudeDesktopProfile) markApplied(m claudeMutation) error {
	if m.LaunchID == "" {
		return nil
	}
	if !claudeProfileID.MatchString(m.LaunchID) {
		return errors.New("invalid launch identity in Claude Desktop mutation")
	}
	for role, target := range p.paths(m.LaunchID) {
		if m.Target == target {
			path := p.appliedFile(m.LaunchID, role)
			if err := writeClaudeStage(path, nil, 0600); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			return syncClaudeDir(path)
		}
	}
	return errors.New("invalid activation destination in Claude Desktop mutation")
}
func (p *claudeDesktopProfile) validMutationTarget(path string) bool {
	if path == filepath.Join(p.dir, "receipt.json") || path == p.agentPath() {
		return true
	}
	id := strings.TrimSuffix(filepath.Base(path), ".json")
	for role, target := range p.paths(id) {
		if path == target && (role != gatewaySettings || claudeProfileID.MatchString(id)) {
			return true
		}
	}
	return false
}
func (p *claudeDesktopProfile) writeFile(path string, before, after []byte) (result error) {
	if !p.validMutationTarget(path) {
		return errors.New("invalid Claude Desktop write destination")
	}
	original, err := stampClaudeFile(path)
	if err != nil {
		return err
	}
	if (original == nil) != (before == nil) || (original != nil && original.Digest != sha256.Sum256(before)) {
		return fmt.Errorf("%w of %s", errClaudeConcurrentEdit, filepath.Base(path))
	}
	if original == nil && after == nil {
		return nil
	}
	dir := p.mutationDir()
	if err = os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("pending Claude Desktop mutation: %w", err)
	}
	defer func() { result = errors.Join(result, p.finishMutation()) }()
	if err = syncClaudeDir(dir); err != nil {
		return err
	}
	stage := filepath.Join(dir, "candidate")
	m := claudeMutation{Target: path, Before: original}
	if p.activating {
		m.LaunchID = p.id
	}
	if after != nil {
		if original == nil {
			err = writeClaudeStage(stage, after, 0600)
		} else {
			err = replaceClaudeStage(path, stage, after)
		}
		if err != nil {
			return err
		}
		if m.After, err = stampClaudeFile(stage); err != nil {
			return err
		}
		if original != nil && m.After.Access != original.Access {
			return errors.New("could not preserve Claude Desktop file access policy")
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	draft := filepath.Join(dir, "draft")
	if err = writeClaudeStage(draft, data, 0600); err != nil {
		return err
	}
	intent := filepath.Join(dir, "intent")
	if err = p.rename(draft, intent, unix.RENAME_EXCL); err != nil {
		return err
	}
	if err = syncClaudeDir(intent); err != nil {
		return err
	}
	switch {
	case after == nil:
		err = p.rename(path, stage, unix.RENAME_EXCL)
	case original == nil:
		err = p.rename(stage, path, unix.RENAME_EXCL)
	default:
		err = p.rename(stage, path, unix.RENAME_SWAP)
	}
	if err != nil {
		return fmt.Errorf("could not atomically update %s: %w", filepath.Base(path), err)
	}
	return errors.Join(syncClaudeDir(path), syncClaudeDir(stage))
}

// Publish the decision before removing a candidate. Otherwise a crash while
// discarding an uninstalled create would resemble a successful exclusive rename.
func clearClaudeMutation(dir string) error {
	intent := filepath.Join(dir, "intent")
	if err := os.Rename(intent, filepath.Join(dir, "retired")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncClaudeDir(intent); err != nil {
		return err
	}
	for _, file := range []string{"candidate", "draft", "undo", "retired"} {
		if err := os.Remove(filepath.Join(dir, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Remove(dir); err != nil {
		return err
	}
	return syncClaudeDir(dir)
}

// A single racing edit has been returned to its original name. Re-read the
// current object for field-level reconciliation. A pending candidate indicates
// a second edit and requires the operator to resolve the two versions.
func (p *claudeDesktopProfile) reconciledMutation(err error) bool {
	if !errors.Is(err, errClaudeConcurrentEdit) {
		return false
	}
	_, statErr := os.Lstat(p.mutationDir())
	return errors.Is(statErr, os.ErrNotExist)
}
func (p *claudeDesktopProfile) finishMutation() error {
	dir := p.mutationDir()
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("unsafe Claude Desktop mutation directory")
	}
	data, err := readPrivate(filepath.Join(dir, "intent"))
	if errors.Is(err, os.ErrNotExist) {
		return clearClaudeMutation(dir)
	}
	if err != nil {
		return err
	}
	var m claudeMutation
	if err = json.Unmarshal(data, &m); err != nil || !p.validMutationTarget(m.Target) || (m.After == nil && m.Before == nil) {
		return errors.New("invalid private Claude Desktop mutation record")
	}
	if err = p.prepareDir(filepath.Dir(m.Target)); err != nil {
		return err
	}
	stage := filepath.Join(dir, "candidate")
	displaced, err := stampClaudeFile(stage)
	if err != nil {
		return err
	}
	if err := errors.Join(syncClaudeDir(m.Target), syncClaudeDir(stage)); err != nil {
		return err
	}
	if sameClaudeStamp(displaced, m.Before) || (m.Before == nil && m.After != nil && displaced == nil) {
		if err := p.markApplied(m); err != nil {
			return err
		}
	}
	if displaced == nil || sameClaudeStamp(displaced, m.After) || sameClaudeStamp(displaced, m.Before) {
		// No swap, a completed create, or exactly the expected prior inode.
		return clearClaudeMutation(dir)
	}
	conflict := fmt.Errorf("%w of %s", errClaudeConcurrentEdit, filepath.Base(m.Target))
	current, err := stampClaudeFile(m.Target)
	if err != nil {
		return errors.Join(conflict, err)
	}
	if m.After == nil {
		if current != nil {
			return fmt.Errorf("%w: both edits retained; inspect private mutation/candidate", conflict)
		}
		if err = p.rename(stage, m.Target, unix.RENAME_EXCL); err != nil {
			return errors.Join(conflict, err)
		}
	} else {
		// Restoring a displaced file must also preserve any second writer. If the
		// public name no longer holds our exact staged inode, keep both for review.
		undo := filepath.Join(dir, "undo")
		if _, err = os.Lstat(undo); err == nil {
			// A previous recovery may have died before or after its exchange. Only
			// repeat if the recorded displaced file still occupies the private name.
			saved, err := readPrivate(undo)
			if err != nil {
				return errors.Join(conflict, err)
			}
			var wanted claudeFileStamp
			if json.Unmarshal(saved, &wanted) != nil || !sameClaudeStamp(displaced, &wanted) {
				return fmt.Errorf("%w: both edits retained; inspect private mutation/candidate", conflict)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.Join(conflict, err)
		} else {
			marker, err := json.Marshal(displaced)
			if err != nil {
				return err
			}
			if err = writeClaudeStage(undo, marker, 0600); err != nil {
				return errors.Join(conflict, err)
			}
			if err = syncClaudeDir(undo); err != nil {
				return errors.Join(conflict, err)
			}
		}
		if !sameClaudeStamp(current, m.After) {
			return fmt.Errorf("%w: both edits retained; inspect private mutation/candidate", conflict)
		}
		if err = p.rename(stage, m.Target, unix.RENAME_SWAP); err != nil {
			return errors.Join(conflict, err)
		}
		parked, err := stampClaudeFile(stage)
		if err != nil {
			return errors.Join(conflict, err)
		}
		if !sameClaudeStamp(parked, m.After) {
			return fmt.Errorf("%w: both edits retained; inspect private mutation/candidate", conflict)
		}
	}
	if err = errors.Join(syncClaudeDir(m.Target), syncClaudeDir(stage)); err != nil {
		return errors.Join(conflict, err)
	}
	return errors.Join(conflict, clearClaudeMutation(dir))
}
