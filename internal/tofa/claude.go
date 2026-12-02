package tofa

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

//go:embed assets/claude/*.mjs
var claudeRelay embed.FS

// Limit the first experimental interface to the CLI modes exercised by the
// integration. In particular client flags cannot replace the launch provider.
func claudeArguments(extra []string) ([]string, error) {
	values := map[string]bool{"--effort": true, "--tools": true, "--allowedTools": true, "--output-format": true, "--session-id": true, "--resume": true, "--max-turns": true}
	flags := map[string]bool{"--bare": true, "--print": true, "-p": true, "--verbose": true, "--include-partial-messages": true}
	for i := 0; i < len(extra); i++ {
		arg := extra[i]
		if flags[arg] {
			continue
		}
		if values[arg] && i+1 < len(extra) && !strings.HasPrefix(extra[i+1], "-") {
			i++
			continue
		}
		if i == len(extra)-1 && !strings.HasPrefix(arg, "-") {
			continue
		}
		return nil, fmt.Errorf("unsupported Claude CLI argument %q; see the experimental launch documentation", arg)
	}
	return extra, nil
}

func claudeRouting(url, token, alias string) map[string]string {
	overrides := map[string]string{
		"ANTHROPIC_AUTH_TOKEN":                     token,
		"ANTHROPIC_BASE_URL":                       url,
		"ANTHROPIC_API_KEY":                        "",
		"ANTHROPIC_MODEL":                          alias,
		"ANTHROPIC_DEFAULT_OPUS_MODEL":             alias,
		"ANTHROPIC_DEFAULT_SONNET_MODEL":           alias,
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":            alias,
		"CLAUDE_CODE_AUTO_MODE_SERVER":             "0",
		"CLAUDE_CODE_AUTO_MODE_MODEL":              alias,
		"CLAUDE_CODE_SUBAGENT_MODEL":               alias,
		"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST":     "",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"API_RETRY_MAX_ATTEMPTS":                   "0",
	}
	for _, provider := range []string{"BEDROCK", "VERTEX", "FOUNDRY", "ANTHROPIC_AWS", "ANTHROPIC_GOOGLE_CLOUD", "MANTLE", "GATEWAY"} {
		overrides["CLAUDE_CODE_USE_"+provider] = ""
	}
	return overrides
}

func claudeEnvironment(overrides map[string]string) []string {
	env := []string{}
	for _, line := range os.Environ() {
		name, _, _ := strings.Cut(line, "=")
		if _, owned := overrides[name]; owned || strings.HasPrefix(name, "CLAUDE_CODE_OAUTH_TOKEN") || name == "TOFA_API_KEY" || name == "NEBIUS_API_KEY" {
			continue
		}
		env = append(env, line)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func (a *App) launchClaude(ctx context.Context, s Store, args []string) error {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return errors.New("experimental Claude CLI requires macOS arm64")
	}
	options := flags("launch claude")
	model := options.String("model", "", "")
	options.Bool("allow-unverified", false, "")
	if err := options.Parse(args); err != nil {
		return err
	}
	if *model == "" && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("noninteractive Claude launch requires --model ID")
	}
	child, err := claudeArguments(options.Args())
	if err != nil {
		return err
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return errors.New("install Node.js 22 or newer on PATH for the Claude relay")
	}
	var executable string
	if a.RunClient == nil {
		executable, err = exec.LookPath("claude")
		if err != nil {
			home, e := os.UserHomeDir()
			if e == nil {
				executable, err = exec.LookPath(filepath.Join(home, ".local", "bin", "claude"))
			}
		}
		if err != nil {
			return errors.New("install Claude Code on PATH or in ~/.local/bin")
		}
	}
	if err = a.onboard(ctx, s, ""); err != nil {
		return err
	}
	config, key, err := s.Credentials()
	if err != nil {
		return err
	}
	models, err := a.models(config.ProjectID, key)
	if err != nil {
		return err
	}
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = Endpoint
	}
	scratch, err := os.MkdirTemp("", "tofa-claude-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	for _, file := range []string{"server.mjs", "nconnect.mjs"} {
		content, err := claudeRelay.ReadFile("assets/claude/" + file)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(scratch, file), content, 0600); err != nil {
			return err
		}
	}
	type catalogEntry struct {
		Model
		Known *modelMetadata `json:"known,omitempty"`
	}
	entries := make([]catalogEntry, 0, len(models))
	for _, model := range models {
		entry := catalogEntry{Model: model}
		if known, err := metadataFor(model.ID); err == nil {
			entry.Known = &known
		}
		entries = append(entries, entry)
	}
	catalogJSON, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	inspect := exec.CommandContext(ctx, node, filepath.Join(scratch, "server.mjs"), "--models")
	inspect.Dir = scratch
	inspect.Env = []string{"HOME=" + scratch, "NCONNECT_HOME=" + scratch}
	inspect.Stdin = bytes.NewReader(catalogJSON)
	raw, err := inspect.Output()
	if err != nil {
		return errors.New("could not inspect the bundled Claude relay model catalog; verify Node.js 22 or newer")
	}
	var definitions []struct{ ID, Alias, Disabled string }
	if err = json.Unmarshal(raw, &definitions); err != nil {
		return fmt.Errorf("invalid Claude relay catalog: %w", err)
	}
	choices := make([]pickerChoice, 0, len(definitions))
	for _, d := range definitions {
		choices = append(choices, pickerChoice{identity: d.ID, status: "experimental (unverified)", disabled: d.Disabled})
	}
	if *model == "" {
		*model, err = a.pickMainModel(ctx, choices, "Claude Code CLI", "Token Factory", "selected main model")
		if err != nil {
			return err
		}
	}
	alias := ""
	var selected catalogEntry
	for i, d := range definitions {
		if d.ID == *model {
			if d.Disabled != "" {
				return fmt.Errorf("Claude model %s: %s", *model, d.Disabled)
			}
			alias = d.Alias
			selected = entries[i]
			break
		}
	}
	if alias == "" {
		return fmt.Errorf("Claude model %s: not available in this project's catalog", *model)
	}
	child = append([]string{"--model", alias}, child...)
	logDir := filepath.Join(s.Dir, "diagnostics", "claude")
	if err = os.MkdirAll(logDir, 0700); err != nil {
		return err
	}
	logFile, err := os.CreateTemp(logDir, "session-*.jsonl")
	if err != nil {
		return err
	}
	defer logFile.Close()
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(secret[:])
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	relay := exec.CommandContext(session, node, filepath.Join(scratch, "server.mjs"))
	relay.Env = []string{"HOME=" + scratch, "NCONNECT_HOME=" + scratch, "NCONNECT_BACKGROUND_MODEL=off", "NCONNECT_STREAM_RETRIES=0"}
	relay.Dir = scratch
	relay.ExtraFiles = []*os.File{logFile}
	input, err := relay.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := relay.StdoutPipe()
	if err != nil {
		return err
	}
	if err = relay.Start(); err != nil {
		return errors.New("could not start Claude relay")
	}
	// The pipe also belongs to this process on abrupt exit. EOF terminates the relay.
	exited := make(chan error, 1)
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(output).ReadString('\n')
		ready <- strings.TrimSpace(line)
		exited <- relay.Wait()
		cancel()
	}()
	defer func() { input.Close(); cancel(); <-exited }()
	if err = json.NewEncoder(input).Encode(map[string]any{"endpoint": endpoint, "project": config.ProjectID, "key": key, "token": token, "model": *model, "entry": selected}); err != nil {
		return errors.New("Claude relay initialization failed")
	}
	var port int
	select {
	case line := <-ready:
		port, _ = strconv.Atoi(line)
	case <-time.After(10 * time.Second):
		return errors.New("Claude relay startup timed out")
	case <-session.Done():
		return errors.New("Claude relay stopped during startup")
	}
	if port <= 0 || port > 65535 {
		return errors.New("Claude relay failed to start; verify Node.js 22 or newer")
	}
	fmt.Fprintln(os.Stderr, "TOFA experimental Claude Code CLI ·", *model, "· diagnostics:", logFile.Name())
	routing := claudeRouting("http://"+net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), token, alias)
	settings, err := json.Marshal(map[string]any{"env": routing, "model": alias})
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(scratch, "settings.json")
	if err = os.WriteFile(settingsPath, settings, 0600); err != nil {
		return err
	}
	child = append([]string{"--settings", settingsPath}, child...)
	env := claudeEnvironment(routing)
	if a.RunClient == nil {
		if err = verifyClaudeRoute(session, executable, settingsPath, env, routing); err != nil {
			return err
		}
	}
	if err = os.WriteFile(filepath.Join(scratch, "route-verified"), nil, 0600); err != nil {
		return errors.New("could not activate the Claude relay")
	}
	if a.RunClient != nil {
		return a.RunClient(child, env)
	}
	cmd := exec.CommandContext(session, executable, child...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() == nil && session.Err() != nil {
		return errors.New("Claude relay exited during the session")
	}
	return err
}
