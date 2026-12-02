package tofa_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	const model = "moonshotai/Kimi-K3.1-Pro"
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
			fmt.Fprint(w, `{"data":[{"id":"moonshotai/Kimi-K3.1-Pro"}]}`)
			return
		}
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		requests.Add(1)
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), model) {
			t.Error("wrong upstream model")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chat-one","model":"moonshotai/Kimi-K3.1-Pro","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":1}}`)
	}))
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "ordinary-test-key")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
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
		endpoint := values["ANTHROPIC_BASE_URL"]
		if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
			t.Fatal("non-loopback client endpoint")
		}
		for _, tc := range []struct {
			token, model string
			want         int
		}{{"invalid", model, 401}, {values["ANTHROPIC_AUTH_TOKEN"], "auto", 400}, {values["ANTHROPIC_AUTH_TOKEN"], model, 200}} {
			req, _ := http.NewRequest("POST", endpoint+"/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":%q,"max_tokens":20,"messages":[{"role":"user","content":"hello"}]}`, tc.model)))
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
		return nil
	}}
	if err := app.Run([]string{"launch", "claude", "--model", model, "--allow-unverified"}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 || os.Getenv("ANTHROPIC_API_KEY") != "ordinary-test-key" {
		t.Error("unexpected request count or changed parent environment")
	}
}

func TestClaudeRejectsRoutingOverrides(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("first qualified platform")
	}
	for _, args := range [][]string{{}, {"--model", "other", "--allow-unverified"}, {"--model", "moonshotai/Kimi-K3.1-Pro"}, {"--model", "moonshotai/Kimi-K3.1-Pro", "--allow-unverified", "--", "--settings", "untrusted.json"}} {
		app := tofa.App{Dir: t.TempDir(), Out: io.Discard}
		err := app.Run(append([]string{"launch", "claude"}, args...))
		if err == nil || !strings.Contains(err.Error(), "Claude") {
			t.Fatalf("expected early Claude option error, got %v", err)
		}
	}
}
