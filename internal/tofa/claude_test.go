package tofa_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kreuzhofer/tofa-launcher/internal/tofa"
)

func TestClaudePublicLaunch(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("first qualified platform")
	}
	for _, tc := range []struct{ model, alias string }{
		{"moonshotai/Kimi-K3.1-Pro", "nebius-kimi-k3-1-pro"},
		{"zai-org/GLM-5.3-Flash", "nebius-glm-5-3-flash"},
		{"deepseek-ai/DeepSeek-V4.1-Flash", "deepseek-ai/DeepSeek-V4.1-Flash"},
		{"NousResearch/Hermes-4-405B", "nebius-hermes-4-405b"},
		{"google/gemma-3-27b-it", "google/gemma-3-27b-it"},
		{"zai-org/GLM-5.4", "zai-org/GLM-5.4"},
		{"deepseek-ai/DeepSeek-V4.1-Flash-1017-fast", "deepseek-ai/DeepSeek-V4.1-Flash-1017-fast"},
	} {
		t.Run(tc.model, func(t *testing.T) { testClaudePublicLaunch(t, tc.model, tc.alias) })
	}
}
func testClaudePublicLaunch(t *testing.T, model, alias string) {
	v := &vault{values: map[string]string{}}
	dir := t.TempDir()
	if err := (tofa.Store{Dir: dir, Vault: v}).Login("test-project", "saved-test-key", "keyring"); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer saved-test-key" || r.URL.Query().Get("ai_project_id") != "test-project" {
			t.Error("wrong upstream identity")
		}
		if r.URL.Path == "/models" {
			fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
			return
		}
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		requests.Add(1)
		body, _ := io.ReadAll(r.Body)
		if (model == "moonshotai/Kimi-K3.1-Pro" || model == "zai-org/GLM-5.3-Flash") && strings.Contains(string(body), "effort-probe") && !strings.Contains(string(body), `"reasoning_effort":"high"`) {
			t.Error("lost native Claude effort")
		}
		if !strings.Contains(string(body), model) {
			t.Error("wrong upstream model")
		}
		if strings.Contains(string(body), "test-rate-limit") {
			w.WriteHeader(429)
			return
		}
		if strings.Contains(string(body), "test-reset") {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
			w.(http.Flusher).Flush()
			conn, b, _ := w.(http.Hijacker).Hijack()
			b.Flush()
			conn.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"chat-one","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":1}}`, model)
	}))
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "ordinary-test-key")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	t.Setenv("CLAUDE_CODE_AUTO_MODE_SERVER", "1")
	t.Setenv("CLAUDE_CODE_AUTO_MODE_MODEL", "ordinary-review-model")
	t.Setenv("CLAUDE_CODE_USE_TEST_UNRELATED", "keep")
	app := tofa.App{Dir: dir, Vault: v, Out: io.Discard, Endpoint: server.URL, RunClient: func(args, env []string) error {
		values := map[string]string{}
		for _, line := range env {
			k, v, _ := strings.Cut(line, "=")
			values[k] = v
		}
		if values["ANTHROPIC_API_KEY"] != "" || values["CLAUDE_CODE_USE_BEDROCK"] != "" || strings.Contains(strings.Join(env, " "), "saved-test-key") {
			t.Fatal("provider credentials or mode leaked")
		}
		if values["CLAUDE_CODE_USE_TEST_UNRELATED"] != "keep" {
			t.Error("discarded unrelated client setting")
		}
		if values["CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST"] != "" {
			t.Error("launcher overrides managed model settings")
		}
		if values["CLAUDE_CODE_AUTO_MODE_SERVER"] != "0" || values["CLAUDE_CODE_AUTO_MODE_MODEL"] != alias {
			t.Fatal("separate review requests must use the Token Factory model")
		}
		endpoint := values["ANTHROPIC_BASE_URL"]
		if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
			t.Fatal("non-loopback client endpoint")
		}
		for _, tc := range []struct {
			token, model string
			want         int
		}{{"invalid", model, 401}, {values["ANTHROPIC_AUTH_TOKEN"], "auto", 400}, {values["ANTHROPIC_AUTH_TOKEN"], model, 200}} {
			req, _ := http.NewRequest("POST", endpoint+"/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":%q,"max_tokens":20,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"effort-probe"}]}`, tc.model)))
			req.Header.Set("Authorization", "Bearer "+tc.token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != tc.want {
				t.Errorf("status %d want %d", res.StatusCode, tc.want)
			}
			if tc.want == 200 && !strings.Contains(string(b), "hello") {
				t.Error("missing translated message")
			}
		}
		for _, tc := range []struct {
			prompt string
			stream bool
			want   int
		}{{"test-rate-limit", false, 429}, {"test-rate-limit", true, 429}, {"test-reset", true, 200}} {
			req, _ := http.NewRequest("POST", endpoint+"/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":%q,"stream":%t,"max_tokens":20,"messages":[{"role":"user","content":%q}]}`, model, tc.stream, tc.prompt)))
			req.Header.Set("Authorization", "Bearer "+values["ANTHROPIC_AUTH_TOKEN"])
			res, e := http.DefaultClient.Do(req)
			if e != nil {
				return e
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != tc.want {
				t.Errorf("%s status %d want %d", tc.prompt, res.StatusCode, tc.want)
			}
			if tc.prompt == "test-reset" && (!strings.Contains(string(b), "event: error") || strings.Contains(string(b), "event: message_stop")) {
				t.Errorf("reset was reported as completed")
			}
		}
		return nil
	}}
	if err := app.Run([]string{"launch", "claude", "--model", model, "--", "--effort", "high"}); err != nil {
		t.Fatal(err)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "diagnostics", "claude", "session-*.jsonl"))
	if len(logs) != 1 {
		t.Fatal("missing diagnostic log")
	}
	log, err := os.Open(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	resetRecorded := false
	scan := bufio.NewScanner(log)
	for scan.Scan() {
		var v map[string]any
		if json.Unmarshal(scan.Bytes(), &v) != nil {
			t.Fatal("invalid diagnostic")
		}
		if v["event"] == "stream_failed" && v["request"] != nil {
			resetRecorded = true
		}
		for _, private := range []string{"test-rate-limit", "test-reset", "saved-test-key", "partial"} {
			if strings.Contains(scan.Text(), private) {
				t.Error("request content in diagnostics")
			}
		}
	}
	if !resetRecorded {
		t.Error("missing correlated stream failure")
	}
	if requests.Load() != 4 || os.Getenv("ANTHROPIC_API_KEY") != "ordinary-test-key" {
		t.Error("unexpected request count or changed parent environment")
	}
}

func TestClaudeRejectsRoutingOverrides(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("first qualified platform")
	}
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--model", ""}, "specify a valid --model ID"},
		{[]string{"--model", "moonshotai/Kimi-K3.1-Pro", "--", "--settings", "untrusted.json"}, "unsupported Claude CLI argument"},
	} {
		app := tofa.App{Dir: t.TempDir(), Out: io.Discard}
		err := app.Run(append([]string{"launch", "claude"}, test.args...))
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("args %q: expected %q, got %v", test.args, test.want, err)
		}
	}
}

func TestClaudeModelExclusions(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("first qualified platform")
	}
	v := &vault{values: map[string]string{}}
	dir := t.TempDir()
	if err := (tofa.Store{Dir: dir, Vault: v}).Login("test-project", "saved-test-key", "keyring"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Error("unexpected inference")
		}
		fmt.Fprint(w, `{"data":[{"id":"zai-org/GLM-5.3-Flash","supported_features":[]},{"id":"NousResearch/Hermes-4-405B","architecture":{"modality":"text->audio"},"supported_features":["tools"]},{"id":"unknown","architecture":{"modality":"text->text"},"supported_features":["tools"]}]}`)
	}))
	defer server.Close()
	app := tofa.App{Dir: dir, Vault: v, Out: io.Discard, Endpoint: server.URL, RunClient: func(args, env []string) error { t.Fatal("unavailable selection launched"); return nil }}
	for id, reason := range map[string]string{"zai-org/GLM-5.3-Flash": "tool calling", "NousResearch/Hermes-4-405B": "text output", "unknown": "Awaiting model metadata", "absent": "not available"} {
		err := app.Run([]string{"launch", "claude", "--model", id})
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestClaudePolicyConflictStopsBeforePrompt(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("first qualified platform")
	}
	v := &vault{values: map[string]string{}}
	dir := t.TempDir()
	if err := (tofa.Store{Dir: dir, Vault: v}).Login("test-project", "saved-test-key", "keyring"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Error("unexpected inference")
		}
		fmt.Fprint(w, `{"data":[{"id":"moonshotai/Kimi-K3.1-Pro"}]}`)
	}))
	defer server.Close()
	bin := t.TempDir()
	record := filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$TOFA_TEST_ARGS\"\nprintf '%s\\n' '" + `{"type":"control_response","response":{"request_id":"tofa-route","subtype":"success","response":{"effective":{"env":{"ANTHROPIC_BASE_URL":"https://managed.invalid"}},"applied":{"model":"managed","apiProvider":"firstParty"}}}}` + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOFA_TEST_ARGS", record)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	app := tofa.App{Dir: dir, Vault: v, Out: io.Discard, Endpoint: server.URL}
	err := app.Run([]string{"launch", "claude", "--model", "moonshotai/Kimi-K3.1-Pro", "--", "user-content-fixture"})
	if err == nil || !strings.Contains(err.Error(), "effective") {
		t.Errorf("expected effective settings refusal, got %v", err)
	}
	used, _ := os.ReadFile(record)
	if len(used) == 0 || strings.Contains(string(used), "user-content-fixture") {
		t.Fatal("preflight received user prompt or never ran")
	}
}
