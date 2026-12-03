package tofa_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kreuzhofer/tofa-launcher/internal/tofa"
)

func TestModelDisableOverridesVerifiedLaunch(t *testing.T) {
	app, out := adapterFixture(t, nil, nil)
	const id = "zai-org/GLM-5.3"
	const reason = "Pending provider repair"
	tofa.SetTestModelDisables(t, `[{"id":"zai-org/GLM-5.3","reason":"Pending provider repair"}]`)
	if err := app.Run([]string{"models"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), id+strings.Repeat("\tUnavailable", 4)) {
		t.Fatalf("matrix did not apply global disable: %s", out)
	}
	app.RunClient = func([]string, []string) error { t.Fatal("disabled model launched"); return nil }
	for _, target := range []string{"codex", "codex-desktop", "claude", "claude-desktop"} {
		out.Reset()
		if err := app.Run([]string{"models", "--target", target}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), id+"\tUnavailable\t"+reason) {
			t.Errorf("%s inventory: %s", target, out)
		}
	}
	if err := app.Run([]string{"launch", "codex", "--model", id}); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("expected disable, got %v", err)
	}
}

func TestScopedMainDisableRetainsGuardianAndDirectCLI(t *testing.T) {
	const model = "moonshotai/Kimi-K3"
	const reason = "Ordinary adapted turns paused"
	tofa.SetTestModelDisables(t, `[{"id":"moonshotai/Kimi-K3","target":"codex","route":"adapted","role":"main","reason":"Ordinary adapted turns paused"}]`)
	var calls atomic.Int32
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); fmt.Fprint(w, "ok") }, func(endpoint, token string) error {
		rejected := adapterRequest(t, endpoint, token, `{"model":"moonshotai/Kimi-K3","input":[]}`)
		body, _ := io.ReadAll(rejected.Body)
		rejected.Body.Close()
		if rejected.StatusCode != 400 || !strings.Contains(string(body), reason) || calls.Load() != 0 {
			t.Fatalf("disabled chat %d %s, calls %d", rejected.StatusCode, body, calls.Load())
		}
		review := adapterRequest(t, endpoint, token, guardianRequestFixture())
		review.Body.Close()
		if review.StatusCode != 200 || calls.Load() != 1 {
			t.Fatalf("allowed Guardian review: %d", review.StatusCode)
		}
		return nil
	})
	original := app.RunClient
	app.RunClient = func(args, env []string) error {
		for _, arg := range args {
			if raw, ok := strings.CutPrefix(arg, "model_catalog_json="); ok {
				path, err := strconv.Unquote(raw)
				if err != nil {
					return err
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				var catalog struct {
					Models []struct{ Slug, Visibility string }
				}
				if err := json.Unmarshal(data, &catalog); err != nil {
					return err
				}
				if len(catalog.Models) != 2 || catalog.Models[1].Slug != model || catalog.Models[1].Visibility != "hide" {
					t.Errorf("Guardian-only descriptor should be hidden from main picker: %v", catalog.Models)
				}
			}
		}
		return original(args, env)
	}
	if err := app.Run([]string{"launch", "codex", "--model", "zai-org/GLM-5.3", "--guardian-model", model}); err != nil {
		t.Fatal(err)
	}
	called := false
	app.RunClient = func([]string, []string) error { called = true; return nil }
	if err := app.Run([]string{"launch", "codex", "--direct", "--model", model}); err != nil || !called {
		t.Fatalf("unaffected direct launch: %v", err)
	}
}

func TestGuardianDisablePreventsAdaptedLaunch(t *testing.T) {
	app, _ := adapterFixture(t, nil, nil)
	tofa.SetTestModelDisables(t, `[{"id":"zai-org/GLM-5.3-Flash","role":"guardian","reason":"Review under maintenance"}]`)
	for _, target := range []string{"codex", "codex-desktop"} {
		if target == "codex-desktop" && runtime.GOOS != "darwin" {
			continue
		}
		err := app.Run([]string{"launch", target, "--model", "moonshotai/Kimi-K3"})
		if err == nil || !strings.Contains(err.Error(), "Guardian model zai-org/GLM-5.3-Flash: Review under maintenance") {
			t.Errorf("%s refused: %v", target, err)
		}
	}
}

func TestDisableRequiresReadableReason(t *testing.T) {
	app, _ := adapterFixture(t, nil, nil)
	tofa.SetTestModelDisables(t, `[{"id":"zai-org/GLM-5.3","reason":" " }]`)
	if err := app.Run([]string{"models", "--target", "codex"}); err == nil || !strings.Contains(err.Error(), "requires a readable reason") {
		t.Fatalf("invalid policy: %v", err)
	}
}
