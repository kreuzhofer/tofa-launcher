package tofa

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const claudeDesktopSlot = "claude-fable-5"

type claudeCatalogEntry struct {
	Model
	Known *modelMetadata `json:"known,omitempty"`
}

type claudeModelDefinition struct{ ID, Alias, Disabled string }

type claudeRelayRuntime struct {
	scratch, node string
	entries       []claudeCatalogEntry
	definitions   []claudeModelDefinition
}

func prepareClaudeRelay(ctx context.Context, models []Model) (_ *claudeRelayRuntime, resultErr error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, errors.New("install Node.js 22 or newer on PATH for the Claude relay")
	}
	scratch, err := os.MkdirTemp("", "tofa-claude-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if resultErr != nil {
			os.RemoveAll(scratch)
		}
	}()
	for _, file := range []string{"server.mjs", "nconnect.mjs", "desktop-binding.mjs"} {
		content, err := claudeRelay.ReadFile("assets/claude/" + file)
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(filepath.Join(scratch, file), content, 0600); err != nil {
			return nil, err
		}
	}
	entries := make([]claudeCatalogEntry, 0, len(models))
	for _, model := range models {
		entry := claudeCatalogEntry{Model: model}
		if known, err := metadataFor(model.ID); err == nil {
			entry.Known = &known
		}
		entries = append(entries, entry)
	}
	catalogJSON, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	inspect := exec.CommandContext(ctx, node, filepath.Join(scratch, "server.mjs"), "--models")
	inspect.Dir = scratch
	inspect.Env = []string{"HOME=" + scratch, "NCONNECT_HOME=" + scratch}
	inspect.Stdin = bytes.NewReader(catalogJSON)
	raw, err := inspect.Output()
	if err != nil {
		return nil, errors.New("could not inspect the bundled Claude relay model catalog; verify Node.js 22 or newer")
	}
	var definitions []claudeModelDefinition
	if err = json.Unmarshal(raw, &definitions); err != nil {
		return nil, fmt.Errorf("invalid Claude relay catalog: %w", err)
	}

	return &claudeRelayRuntime{scratch: scratch, node: node, entries: entries, definitions: definitions}, nil
}

func (r *claudeRelayRuntime) Close() { os.RemoveAll(r.scratch) }
func (r *claudeRelayRuntime) Choices() []pickerChoice {
	choices := make([]pickerChoice, 0, len(r.definitions))
	for _, d := range r.definitions {
		choices = append(choices, pickerChoice{identity: d.ID, status: "experimental (unverified)", disabled: d.Disabled})
	}
	return choices
}

type claudeRelaySelection struct {
	entry claudeCatalogEntry
	alias string
}

func (r *claudeRelayRuntime) Select(model string) (claudeRelaySelection, error) {
	for i, d := range r.definitions {
		if d.ID != model {
			continue
		}
		if d.Disabled != "" {
			return claudeRelaySelection{}, fmt.Errorf("Claude model %s: %s", model, d.Disabled)
		}
		return claudeRelaySelection{r.entries[i], d.Alias}, nil
	}
	return claudeRelaySelection{}, fmt.Errorf("Claude model %s: not available in this project's catalog", model)
}

type claudeRelaySession struct {
	URL, Token string
	Context    context.Context
	runtime    *claudeRelayRuntime
	input      io.WriteCloser
	cancel     context.CancelFunc
	exited     <-chan struct{}
}

func (s *claudeRelaySession) Activate() error {
	if err := os.WriteFile(filepath.Join(s.runtime.scratch, "route-verified"), nil, 0600); err != nil {
		return errors.New("could not activate the Claude relay")
	}
	return nil
}
func (s *claudeRelaySession) Close() {
	s.input.Close()
	s.cancel()
	<-s.exited
}

func (r *claudeRelayRuntime) Start(ctx context.Context, endpoint, project, key string, selected claudeRelaySelection, log *os.File, desktopSessionDir string) (_ *claudeRelaySession, resultErr error) {
	scratch, node := r.scratch, r.node
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(secret[:])
	session, cancel := context.WithCancel(ctx)
	defer func() {
		if resultErr != nil {
			cancel()
		}
	}()
	relay := exec.CommandContext(session, node, filepath.Join(scratch, "server.mjs"))
	relay.Env = []string{"HOME=" + scratch, "NCONNECT_HOME=" + scratch, "NCONNECT_BACKGROUND_MODEL=off", "NCONNECT_STREAM_RETRIES=0"}
	if desktopSessionDir != "" {
		relay.Env = append(relay.Env, "NCONNECT_REQUEST_DIAGNOSTICS=0")
	}
	relay.Dir = scratch
	relay.ExtraFiles = []*os.File{log}
	input, err := relay.StdinPipe()
	if err != nil {
		return nil, err
	}
	defer func() {
		if resultErr != nil {
			input.Close()
		}
	}()
	output, err := relay.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = relay.Start(); err != nil {
		return nil, errors.New("could not start Claude relay")
	}
	// The pipe also belongs to this process on abrupt exit. EOF terminates the relay.
	exited := make(chan struct{})
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(output).ReadString('\n')
		ready <- strings.TrimSpace(line)
		relay.Wait()
		close(exited)
		cancel()
	}()
	defer func() {
		if resultErr != nil {
			input.Close()
			cancel()
			<-exited
		}
	}()
	config := map[string]any{"endpoint": endpoint, "project": project, "key": key, "token": token, "model": selected.entry.ID, "entry": selected.entry}
	if desktopSessionDir != "" {
		config["desktopSlot"] = claudeDesktopSlot
		config["sessionDirectory"] = desktopSessionDir
	}
	if err = json.NewEncoder(input).Encode(config); err != nil {
		return nil, errors.New("Claude relay initialization failed")
	}
	var port int
	select {
	case line := <-ready:
		port, _ = strconv.Atoi(line)
	case <-time.After(10 * time.Second):
		return nil, errors.New("Claude relay startup timed out")
	case <-session.Done():
		return nil, errors.New("Claude relay stopped during startup")
	}
	if port <= 0 || port > 65535 {
		return nil, errors.New("Claude relay failed to start; verify Node.js 22 or newer")
	}
	return &claudeRelaySession{URL: "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), Token: token, Context: session, runtime: r, input: input, cancel: cancel, exited: exited}, nil
}
