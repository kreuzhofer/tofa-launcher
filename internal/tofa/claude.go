package tofa

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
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
	_, err = exec.LookPath("node")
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
	inventory, err := resolveModelInventory(models, "claude", "relay", "")
	if err != nil {
		return err
	}
	if *model == "" {
		*model, err = a.pickMainModel(ctx, inventory.choices, "Claude Code CLI", "Token Factory", "selected main model")
		if err != nil {
			return err
		}
	}
	_, err = inventory.require("Claude", *model)
	if err != nil {
		return err
	}
	metadata := inventory.registry.Models[*model]
	alias := metadata.ClaudeAlias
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
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	relay, err := prepareClaudeRelay()
	if err != nil {
		return err
	}
	defer relay.Close()
	gateway, err := relay.Start(ctx, endpoint, config.ProjectID, key, *model, metadata, logFile, "")
	if err != nil {
		return err
	}
	defer gateway.Close()
	session := gateway.Context
	fmt.Fprintln(os.Stderr, "TOFA experimental Claude Code CLI ·", *model, "· diagnostics:", logFile.Name())
	routing := claudeRouting(gateway.URL, gateway.Token, alias)
	settings, err := json.Marshal(map[string]any{"env": routing, "model": alias})
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(relay.scratch, "settings.json")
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
	if err = gateway.Activate(); err != nil {
		return err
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
