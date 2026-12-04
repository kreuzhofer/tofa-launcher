package tofa

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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

type claudeRelayRuntime struct {
	scratch, node string
}

func prepareClaudeRelay() (_ *claudeRelayRuntime, resultErr error) {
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
	return &claudeRelayRuntime{scratch: scratch, node: node}, nil
}

func (r *claudeRelayRuntime) Close() { os.RemoveAll(r.scratch) }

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

func (r *claudeRelayRuntime) Start(ctx context.Context, endpoint, project, key string, model string, inventory modelInventory, log *os.File, desktopSessionDir string) (_ *claudeRelaySession, resultErr error) {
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
	config := map[string]any{"endpoint": inventory.modelEndpoint(model, endpoint), "project": project, "key": key, "token": token, "model": model, "metadata": inventory.registry.Models[model]}
	if ep := inventory.dedicated[model]; ep != nil {
		config["translationModel"] = ep.templateBase
	}
	if desktopSessionDir != "" {
		disabled := make(map[string]string)
		for _, rule := range inventory.registry.Disables {
			if reason := inventory.registry.disableReason(rule.ID, inventory.target, inventory.route, "main"); reason != "" {
				disabled[rule.ID] = reason
			}
		}
		config["disabledMains"] = disabled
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
