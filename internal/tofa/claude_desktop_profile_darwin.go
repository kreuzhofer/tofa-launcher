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

// This order is the receipt format and the activation order. Restore in reverse.
const (
	gatewaySettings = iota
	profileLibrary
	thirdPartySelector
	ordinarySelector
	profileFileCount
)

type claudeFile struct {
	Before []byte
	Set    map[string]any
}
type claudeReceipt struct {
	TrackWrites bool
	Log         *claudeRecoveryLog
	ID          string
	Agent       []byte
	Files       []claudeFile
}
type claudeDesktopProfile struct {
	activating    bool
	rename        func(string, string, uint32) error
	log           *claudeRecoveryLog
	persist       func(path string, before, after []byte) error
	home, dir, id string
	lock          *os.File
	receipt       *claudeReceipt
	watch         *os.File
}

var errClaudeDesktopOwned = errors.New("another TOFA launch owns Claude Desktop")

func lockClaudeDesktopProfile() (*claudeDesktopProfile, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(home) {
		return nil, errors.New("Claude Desktop requires an absolute home directory")
	}
	home = filepath.Clean(home)
	p := &claudeDesktopProfile{rename: unix.RenamexNp, home: home, dir: filepath.Join(home, "Library/Application Support/TOFA/claude-desktop-recovery")}
	p.persist = p.writeFile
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
	if p.id, err = newClaudeProfileID(); err != nil {
		p.lock.Close()
		return nil, err
	}
	return p, nil
}
func newClaudeProfileID() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	nonce[6] = nonce[6]&15 | 64
	nonce[8] = nonce[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:]), nil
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

const maxClaudeSettingsSize = 16 << 20

func encodeClaudeSettings(obj map[string]any) ([]byte, error) {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err == nil && len(data) > maxClaudeSettingsSize {
		return nil, errors.New("generated Claude Desktop settings exceed 16 MiB")
	}
	return data, err
}

func readClaudeFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxClaudeSettingsSize {
		return nil, fmt.Errorf("unsafe Claude Desktop file %s", filepath.Base(path))
	}
	return os.ReadFile(path)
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

func (p *claudeDesktopProfile) inspectDestination(path string) error {
	lease, err := p.lock.Stat()
	if err != nil {
		return err
	}
	nearest := true
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			if !info.IsDir() {
				return errors.New("Claude Desktop profile requires real directories")
			}
			if nearest {
				if unix.Access(dir, unix.W_OK|unix.X_OK) != nil {
					return errors.New("Claude Desktop requires a writable profile directory")
				}
				if info.Sys().(*syscall.Stat_t).Dev != lease.Sys().(*syscall.Stat_t).Dev {
					return errors.New("Claude Desktop recovery requires profile files on the same volume")
				}
				nearest = false
			}
		}
		if dir == p.home {
			break
		}
	}
	return nil
}

// Inspect every destination before an ordinary instance is asked to quit.
func (p *claudeDesktopProfile) snapshot() ([]claudeFile, []any, error) {
	var files []claudeFile
	var entries []any
	paths := p.paths(p.id)
	for role, path := range append(paths, p.agentPath()) {
		if err := p.inspectDestination(path); err != nil {
			return nil, nil, err
		}
		raw, err := readClaudeFile(path)
		if err != nil {
			return nil, nil, err
		}
		if path == p.agentPath() {
			if raw != nil {
				return nil, nil, errors.New("Claude Desktop recovery LaunchAgent path is already occupied")
			}
			break
		}
		obj, err := claudeObject(raw)
		if err != nil {
			return nil, nil, err
		}
		switch role {
		case gatewaySettings:
			if raw != nil {
				return nil, nil, errors.New("temporary Claude Desktop profile already exists")
			}
		case profileLibrary:
			if _, exists := obj["hybridPointer"]; exists {
				return nil, nil, errors.New("Claude Desktop uses a managed deployment pointer")
			}
			if value := obj["appliedId"]; value != nil {
				if _, ok := value.(string); !ok {
					return nil, nil, errors.New("invalid Claude Desktop applied profile ID")
				}
			}
			if value, exists := obj["entries"]; exists {
				list, ok := value.([]any)
				if !ok {
					return nil, nil, errors.New("invalid Claude Desktop profile entries")
				}
				seen := map[string]bool{p.id: true}
				for _, v := range list {
					m, _ := v.(map[string]any)
					id, _ := m["id"].(string)
					if id == "" || seen[id] {
						return nil, nil, errors.New("invalid or occupied Claude Desktop profile entry")
					}
					seen[id] = true
				}
				entries = list
			}
		case thirdPartySelector, ordinarySelector:
			if v, exists := obj["deploymentMode"]; exists && v != "3p" && v != "1p" && v != "any" {
				return nil, nil, errors.New("unrecognized Claude Desktop deployment mode")
			}
		}
		files = append(files, claudeFile{Before: raw})
	}
	return files, entries, nil
}
func (p *claudeDesktopProfile) plan(gateway, bearer, model string) ([]claudeFile, [][]byte, error) {
	label := model + " (Token Factory)"
	entry := map[string]any{"id": p.id, "name": label}
	sets := []map[string]any{
		{"inferenceProvider": "gateway", "inferenceGatewayAuthScheme": "bearer", "inferenceGatewayBaseUrl": gateway, "inferenceGatewayApiKey": bearer, "inferenceModels": []any{map[string]any{"name": claudeDesktopSlot, "labelOverride": label}}},
		{"appliedId": p.id, "entries": []any{entry}}, {"deploymentMode": "3p"}, {"deploymentMode": "3p"},
	}
	files, entries, err := p.snapshot()
	if err != nil {
		return nil, nil, err
	}
	sets[profileLibrary]["entries"] = append(entries, entry)
	outputs := make([][]byte, len(files))
	for role := range files {
		files[role].Set = sets[role]
		obj, err := claudeObject(files[role].Before)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(obj, sets[role])
		outputs[role], err = encodeClaudeSettings(obj)
		if err != nil {
			return nil, nil, err
		}
	}
	return files, outputs, nil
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
	id := p.id
	agent, err := claudeLaunchAgent()
	if err != nil {
		return err
	}
	receipt := &claudeReceipt{ID: id, Agent: agent, Log: p.log, TrackWrites: true}
	files, outputs, err := p.plan(gateway, bearer, model)
	if err != nil {
		return err
	}
	receipt.Files = files
	paths := p.paths(id)
	for _, path := range append(paths, p.agentPath()) {
		if err = p.prepareDir(filepath.Dir(path)); err != nil {
			return err
		}
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if p.watch, err = startClaudeWatch(id); err != nil {
		return err
	}
	p.receipt = receipt
	if err = p.persist(filepath.Join(p.dir, "receipt.json"), nil, data); err != nil {
		return err
	}
	if err = p.persist(p.agentPath(), nil, agent); err != nil {
		return err
	}

	p.activating = true
	defer func() { p.activating = false }()
	for i, path := range paths {
		if err = p.persist(path, files[i].Before, outputs[i]); err != nil {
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
		if i == gatewaySettings && len(obj) != len(p.receipt.Files[i].Set) {
			return errors.New("unrecognized setting in temporary Claude Desktop profile")
		}
		if i == profileLibrary {
			if _, ok := obj["hybridPointer"]; ok {
				return errors.New("Claude Desktop switched to a managed deployment pointer")
			}
		}
		for k, v := range p.receipt.Files[i].Set {
			if i == gatewaySettings && k == "inferenceGatewayApiKey" && sealedClaudeKey(obj[k]) {
				continue
			}
			if i == profileLibrary && k == "entries" {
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
	if err := p.finishMutation(); err != nil {
		if !p.reconciledMutation(err) {
			return err
		}
		defer func() { outcome = errors.Join(outcome, err) }()
	}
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
	if err = dec.Decode(&r); err != nil || !claudeProfileID.MatchString(r.ID) || len(r.Files) != profileFileCount || len(r.Agent) == 0 {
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
	meta, err := readClaudeFile(paths[profileLibrary])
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
		if r.TrackWrites {
			if _, err := os.Lstat(p.appliedFile(r.ID, i)); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
		}
		err := p.restoreClaudeFile(paths[i], r.Files[i], i, r.ID)
		if p.reconciledMutation(err) {
			err = p.restoreClaudeFile(paths[i], r.Files[i], i, r.ID)
		}
		if err != nil {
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
		if err = p.persist(p.agentPath(), r.Agent, nil); err != nil {
			return err
		}
	}
	for role := range paths {
		if err := os.Remove(p.appliedFile(r.ID, role)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := syncClaudeDir(path); err != nil {
		return err
	}
	return p.persist(path, raw, nil)
}
func (p *claudeDesktopProfile) restoreClaudeFile(path string, f claudeFile, index int, id string) error {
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
		if index == profileLibrary && key == "entries" {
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
		if reflect.DeepEqual(now, owned) || (index == gatewaySettings && key == "inferenceGatewayApiKey" && sealedClaudeKey(now)) {
			if had {
				obj[key] = prior
			} else {
				delete(obj, key)
			}
		} else {
			conflicts = append(conflicts, fmt.Errorf("ownership conflict in %s field %s", filepath.Base(path), key))
		}
	}
	// A concurrent deletion leaves no owned fields to remove. Preserve the
	// absence and report any conflict with values needed for restoration.
	if raw == nil {
		return errors.Join(conflicts...)
	}
	var result []byte
	if reflect.DeepEqual(before, obj) {
		result = f.Before
	} else {
		result, err = encodeClaudeSettings(obj)
		if err != nil {
			return err
		}
	}
	if !bytes.Equal(raw, result) {
		if err := p.persist(path, raw, result); err != nil {
			return err
		}
	}
	return errors.Join(conflicts...)
}
