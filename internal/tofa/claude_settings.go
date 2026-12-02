package tofa

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
)

// Ask the installed client to merge its own policy sources. The control request
// receives no user prompt, has no session history and cannot forward inference.
func verifyClaudeRoute(ctx context.Context, executable, settings string, env []string, routing map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "--bare", "--settings", settings, "--model", routing["ANTHROPIC_MODEL"], "-p", "--no-session-persistence", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	cmd.Env = env
	cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"tofa-route","request":{"subtype":"get_settings"}}` + "\n")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return errors.New("could not check effective Claude settings")
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(out, limit+1))
	if err != nil || len(raw) > limit {
		cancel()
		cmd.Wait()
		return errors.New("effective Claude settings response was incomplete or oversized")
	}
	if cmd.Wait() != nil {
		return errors.New("installed client could not report its effective Claude settings")
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), limit)
	for scanner.Scan() {
		var response struct {
			Type     string
			Response struct {
				RequestID string `json:"request_id"`
				Subtype   string
				Response  struct {
					Effective struct {
						Env          map[string]string
						APIKeyHelper string
					}
					Applied struct{ Model, APIProvider string }
				}
			}
		}
		if json.Unmarshal(scanner.Bytes(), &response) != nil || response.Type != "control_response" || response.Response.RequestID != "tofa-route" {
			continue
		}
		settings := response.Response.Response
		if response.Response.Subtype != "success" || settings.Applied.Model != routing["ANTHROPIC_MODEL"] || settings.Applied.APIProvider != "firstParty" || settings.Effective.APIKeyHelper != "" {
			break
		}
		for name, want := range routing {
			if settings.Effective.Env[name] != want {
				return errors.New("effective Claude provider settings conflict with this launch; check managed or local routing policy")
			}
		}
		return nil
	}
	return errors.New("effective Claude settings did not confirm the requested model and provider; check managed policy or Claude Code compatibility")
}
