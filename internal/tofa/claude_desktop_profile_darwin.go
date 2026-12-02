package tofa

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const claudeRecoveryAgent = "org.tofa.claude-desktop-recovery"

type claudeFile struct {
	Before []byte
	Set    map[string]any
}
type claudeReceipt struct {
	Log   *claudeRecoveryLog
	ID    string
	Agent []byte
	Files []claudeFile
}
type claudeDesktopProfile struct {
	log       *claudeRecoveryLog
	persist   func(path string, before, after []byte) error
	home, dir string
	lock      *os.File
	receipt   *claudeReceipt
	watch     *os.File
}

var errClaudeDesktopOwned = errors.New("another TOFA launch owns Claude Desktop")

func lockClaudeDesktopProfile() (*claudeDesktopProfile, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	p := &claudeDesktopProfile{persist: writeClaudeFile, home: home, dir: filepath.Join(home, "Library/Application Support/TOFA/claude-desktop-recovery")}
	if err = p.prepareDir(p.dir); err != nil {
		return nil, err
	}
	if err = privateDir(p.dir); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(filepath.Join(p.dir, "lease"), syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_CREAT|syscall.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	p.lock = os.NewFile(uintptr(fd), "claude-desktop-lease")
	if err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		p.lock.Close()
		return nil, errClaudeDesktopOwned
	}
	return p, nil
}
func acquireClaudeDesktopProfile() (*claudeDesktopProfile, error) {
	if err := checkClaudeDesktopPolicy(); err != nil {
		return nil, err
	}
	p, err := lockClaudeDesktopProfile()
	if err != nil {
		return nil, err
	}
	if err = p.recover(""); err != nil {
		p.lock.Close()
		return nil, err
	}
	return p, nil
}
func (p *claudeDesktopProfile) prepareDir(dir string) error {
	rel, err := filepath.Rel(p.home, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("invalid Claude Desktop profile location")
	}
	current := p.home
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0700); err == nil {
			if err = syncClaudeDir(current); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("Claude Desktop profile requires real directories")
		}
	}
	return nil
}
func (p *claudeDesktopProfile) paths(id string) []string {
	root := filepath.Join(p.home, "Library/Application Support")
	lib := filepath.Join(root, "Claude-3p/configLibrary")
	return []string{filepath.Join(lib, id+".json"), filepath.Join(lib, "_meta.json"), filepath.Join(root, "Claude-3p/claude_desktop_config.json"), filepath.Join(root, "Claude/claude_desktop_config.json")}
}
func (p *claudeDesktopProfile) agentPath() string {
	return filepath.Join(p.home, "Library/LaunchAgents", claudeRecoveryAgent+".plist")
}
func syncClaudeDir(path string) error {
	f, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func readClaudeFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, fmt.Errorf("unsafe Claude Desktop file %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

// Compare again after staging to detect edits made while writing the new file.
func writeClaudeFile(path string, before, after []byte) error {
	check := func() error {
		current, err := readClaudeFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, before) || (current == nil) != (before == nil) {
			return fmt.Errorf("concurrent edit of %s", filepath.Base(path))
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if after == nil {
		if before == nil {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		return syncClaudeDir(path)
	}
	stage, err := os.CreateTemp(filepath.Dir(path), ".tofa-profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	if before != nil {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err = stage.Chmod(info.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err = stage.Write(after); err != nil {
		return err
	}
	if err = stage.Sync(); err != nil {
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	if before == nil {
		// Install the staged inode only at an unoccupied destination.
		err = unix.RenamexNp(stage.Name(), path, unix.RENAME_EXCL)
	} else if err = check(); err == nil {
		err = os.Rename(stage.Name(), path)
	}
	if err != nil {
		return err
	}
	return syncClaudeDir(path)
}
func claudeObject(raw []byte) (map[string]any, error) {
	obj := map[string]any{}
	if raw == nil {
		return obj, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, errors.New("invalid Claude Desktop JSON object")
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("unexpected trailing Claude Desktop configuration")
	}
	return obj, nil
}
func (p *claudeDesktopProfile) Activate(gateway, bearer, model string) error {
	if err := checkClaudeDesktopPolicy(); err != nil {
		return err
	}
	if running, err := claudeDesktopRunning(); err != nil {
		return err
	} else if running {
		return errors.New("quit Claude Desktop before switching deployment")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	nonce[6] = nonce[6]&15 | 64
	nonce[8] = nonce[8]&63 | 128
	id := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:])
	agent, err := claudeLaunchAgent()
	if err != nil {
		return err
	}
	receipt := &claudeReceipt{ID: id, Agent: agent, Log: p.log}
	label := model + " (Token Factory)"
	entry := map[string]any{"id": id, "name": label}
	sets := []map[string]any{
		{"inferenceProvider": "gateway", "inferenceGatewayAuthScheme": "bearer", "inferenceGatewayBaseUrl": gateway, "inferenceGatewayApiKey": bearer, "inferenceModels": []any{map[string]any{"name": claudeDesktopSlot, "labelOverride": label}}},
		{"appliedId": id, "entries": []any{entry}}, {"deploymentMode": "3p"}, {"deploymentMode": "3p"},
	}
	paths := p.paths(id)
	for i, path := range paths {
		if err = p.prepareDir(filepath.Dir(path)); err != nil {
			return err
		}
		raw, err := readClaudeFile(path)
		if err != nil {
			return err
		}
		obj, err := claudeObject(raw)
		if err != nil {
			return err
		}
		if i == 0 && raw != nil {
			return errors.New("temporary Claude Desktop profile already exists")
		}
		if i == 1 {
			if _, exists := obj["hybridPointer"]; exists {
				return errors.New("Claude Desktop uses a managed deployment pointer")
			}
			if entries, exists := obj["entries"]; exists {
				list, ok := entries.([]any)
				if !ok {
					return errors.New("invalid Claude Desktop profile entries")
				}
				for _, v := range list {
					m, ok := v.(map[string]any)
					if !ok || m["id"] == id {
						return errors.New("invalid or occupied Claude Desktop profile entry")
					}
				}
				sets[i]["entries"] = append(list, entry)
			}
		}
		receipt.Files = append(receipt.Files, claudeFile{raw, sets[i]})
	}
	if err = p.prepareDir(filepath.Dir(p.agentPath())); err != nil {
		return err
	}
	old, err := readClaudeFile(p.agentPath())
	if err != nil {
		return err
	}
	if old != nil {
		return errors.New("Claude Desktop recovery LaunchAgent path is already occupied")
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if err = p.persist(filepath.Join(p.dir, "receipt.json"), nil, data); err != nil {
		return err
	}
	p.receipt = receipt
	if err = p.persist(p.agentPath(), nil, agent); err != nil {
		return err
	}
	if p.watch, err = startClaudeWatch(id); err != nil {
		return err
	}
	for i, path := range paths {
		f := receipt.Files[i]
		obj, _ := claudeObject(f.Before)
		maps.Copy(obj, f.Set)
		data, err := json.MarshalIndent(obj, "", "  ")
		if err != nil {
			return err
		}
		if err = p.persist(path, f.Before, data); err != nil {
			return err
		}
	}
	return nil
}

func sealedClaudeKey(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	payload, ok := strings.CutPrefix(s, "__sealed__:v1:")
	if !ok {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	return err == nil && len(decoded) > 0
}
func (p *claudeDesktopProfile) Verify() error {
	if p.receipt == nil {
		return errors.New("Claude Desktop deployment is inactive")
	}
	if err := checkClaudeDesktopPolicy(); err != nil {
		return err
	}
	for i, path := range p.paths(p.receipt.ID) {
		raw, err := readClaudeFile(path)
		if err != nil {
			return err
		}
		obj, err := claudeObject(raw)
		if err != nil {
			return err
		}
		if i == 0 && len(obj) != len(p.receipt.Files[i].Set) {
			return errors.New("unrecognized setting in temporary Claude Desktop profile")
		}
		if i == 1 {
			if _, ok := obj["hybridPointer"]; ok {
				return errors.New("Claude Desktop switched to a managed deployment pointer")
			}
		}
		for k, v := range p.receipt.Files[i].Set {
			if i == 0 && k == "inferenceGatewayApiKey" && sealedClaudeKey(obj[k]) {
				continue
			}
			if i == 1 && k == "entries" {
				list, ok := obj[k].([]any)
				expected := v.([]any)
				count := 0
				for _, entry := range list {
					m, _ := entry.(map[string]any)
					if m["id"] == p.receipt.ID {
						if !reflect.DeepEqual(entry, expected[len(expected)-1]) {
							return errors.New("Claude Desktop profile label changed")
						}
						count++
					}
				}
				if !ok || count != 1 {
					return errors.New("Claude Desktop temporary profile entry changed")
				}
				continue
			}
			if !reflect.DeepEqual(obj[k], v) {
				return fmt.Errorf("Claude Desktop effective %s differs in %s", k, filepath.Base(path))
			}
		}
	}
	return nil
}
func (p *claudeDesktopProfile) Close() error {
	defer p.lock.Close()
	if p.watch != nil {
		defer func() { p.watch.Write([]byte{1}); p.watch.Close() }()
	}
	if p.receipt == nil {
		return nil
	}
	return p.recover(p.receipt.ID)
}

var claudeProfileID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func (p *claudeDesktopProfile) recover(onlyID string) (outcome error) {
	path := filepath.Join(p.dir, "receipt.json")
	raw, err := readPrivate(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var r claudeReceipt
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err = dec.Decode(&r); err != nil || !claudeProfileID.MatchString(r.ID) || len(r.Files) != 4 || len(r.Agent) == 0 {
		return errors.New("invalid private Claude Desktop recovery receipt")
	}
	if onlyID != "" && onlyID != r.ID {
		return nil
	}
	defer func() {
		phase := "restored"
		if outcome != nil {
			phase = "restoration_conflict"
		}
		outcome = errors.Join(outcome, r.Log.record(phase))
	}()
	paths := p.paths(r.ID)
	for _, file := range paths {
		if err = p.prepareDir(filepath.Dir(file)); err != nil {
			return err
		}
	}
	meta, err := readClaudeFile(paths[1])
	if err != nil {
		return err
	}
	obj, err := claudeObject(meta)
	if err != nil {
		return err
	}
	if obj["appliedId"] == r.ID {
		if err = quitClaudeDesktop(); err != nil {
			return err
		}
	}
	var failures []error
	for i := len(paths) - 1; i >= 0; i-- {
		if err := restoreClaudeFile(paths[i], r.Files[i], i, r.ID); err != nil {
			failures = append(failures, err)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return fmt.Errorf("%w; private recovery receipt retained", err)
	}
	if err = p.prepareDir(filepath.Dir(p.agentPath())); err != nil {
		return err
	}
	current, err := readClaudeFile(p.agentPath())
	if err != nil {
		return err
	}
	if current != nil {
		if err = writeClaudeFile(p.agentPath(), r.Agent, nil); err != nil {
			return err
		}
	}
	return writeClaudeFile(path, raw, nil)
}
func restoreClaudeFile(path string, f claudeFile, index int, id string) error {
	raw, err := readClaudeFile(path)
	if err != nil {
		return err
	}
	if bytes.Equal(raw, f.Before) && (raw == nil) == (f.Before == nil) {
		return nil
	}
	before, err := claudeObject(f.Before)
	if err != nil {
		return err
	}
	obj, err := claudeObject(raw)
	if err != nil {
		return err
	}
	var conflicts []error
	for key, owned := range f.Set {
		prior, had := before[key]
		now, exists := obj[key]
		if (had && reflect.DeepEqual(prior, owned)) || (had == exists && reflect.DeepEqual(prior, now)) {
			continue
		}
		if index == 1 && key == "entries" {
			list, ok := now.([]any)
			if ok {
				keep := []any{}
				found := false
				for _, v := range list {
					entry, _ := v.(map[string]any)
					if entry["id"] != id {
						keep = append(keep, v)
						continue
					}
					expected, ok := owned.([]any)
					if found || !ok || len(expected) == 0 || !reflect.DeepEqual(v, expected[len(expected)-1]) {
						conflicts = append(conflicts, errors.New("ownership conflict in _meta.json entries"))
						keep = append(keep, v)
					}
					found = true
				}
				if len(keep) > 0 || had {
					obj[key] = keep
				} else {
					delete(obj, key)
				}
				continue
			}
		}
		if reflect.DeepEqual(now, owned) || (index == 0 && key == "inferenceGatewayApiKey" && sealedClaudeKey(now)) {
			if had {
				obj[key] = prior
			} else {
				delete(obj, key)
			}
		} else {
			conflicts = append(conflicts, fmt.Errorf("ownership conflict in %s field %s", filepath.Base(path), key))
		}
	}
	var result []byte
	if reflect.DeepEqual(before, obj) {
		result = f.Before
	} else {
		result, err = json.MarshalIndent(obj, "", "  ")
		if err != nil {
			return err
		}
	}
	if !bytes.Equal(raw, result) {
		if err := writeClaudeFile(path, raw, result); err != nil {
			return err
		}
	}
	return errors.Join(conflicts...)
}
