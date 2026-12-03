package tofa_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kreuzhofer/tofa-launcher/internal/tofa"
)

func TestDesktopSupportedMainLaunchesWithoutExperimentalOptIn(t *testing.T) {
	for _, main := range []string{"deepseek-ai/DeepSeek-V4.1-Flash", "zai-org/GLM-5.3"} {
		t.Run(main, func(t *testing.T) {
			bundle, capture := desktopFixture(t, "normal")
			app, output := adapterFixture(t, nil, nil)
			if err := app.Run([]string{"launch", "codex-desktop", "--app-bundle", bundle, "--model", main}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(capture); err != nil {
				t.Fatal("supported selection did not launch desktop:", err)
			}
			for _, want := range []string{"Main: " + main, "Guardian: zai-org/GLM-5.3-Flash", "Status: supported", "Route: adapted", "Naming: nvidia/Nemotron-3_5-Lightning"} {
				if !strings.Contains(output.String(), want) {
					t.Errorf("missing %q in %s", want, output.String())
				}
			}
		})
	}
}

func TestDesktopExplicitMainAndGuardianMetadata(t *testing.T) {
	for _, model := range []struct {
		id      string
		context float64
		images  bool
	}{
		{"zai-org/GLM-5.3-Flash", 1024000, true},
		{"deepseek-ai/DeepSeek-V4.1-Flash", 1048000, true},
		{"zai-org/GLM-5.3", 1024000, false},
		{"moonshotai/Kimi-K3", 1024000, true},
		{"nvidia/Nemotron-3-Ultra-550b-a55b", 1048576, false},
	} {
		t.Run(model.id, func(t *testing.T) {
			bundle, capture := desktopFixture(t, "ignore")
			app, output := adapterFixture(t, nil, nil)
			child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", model.id)
			data, err := os.ReadFile(child.CatalogPath)
			if err != nil {
				t.Fatal(err)
			}
			var catalog struct{ Models []map[string]any }
			if err := json.Unmarshal(data, &catalog); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range catalog.Models {
				if entry["slug"] != model.id {
					continue
				}
				found = true
				modalities := entry["input_modalities"].([]any)
				if entry["context_window"] != model.context || (len(modalities) == 2) != model.images || entry["auto_review_model_override"] != "zai-org/GLM-5.3-Flash" {
					t.Fatalf("incorrect model-specific metadata: %v", entry)
				}
			}
			stop()
			if !found {
				t.Fatal("selected main missing from engine catalog")
			}
			status := "experimental (unverified)"
			if model.id == "deepseek-ai/DeepSeek-V4.1-Flash" || model.id == "zai-org/GLM-5.3" {
				status = "supported"
			}
			for _, want := range []string{"Main: " + model.id, "Guardian: zai-org/GLM-5.3-Flash", "Status: " + status, "Route: adapted"} {
				if !strings.Contains(output.String(), want) {
					t.Fatalf("missing %q in %s", want, output.String())
				}
			}
		})
	}
}

func TestDesktopRejectsInvalidSelectionBeforeStartingTarget(t *testing.T) {
	for _, tc := range []struct {
		name, main, catalog, want string
		flags                     []string
	}{
		{name: "missing main", want: "explicit --model"},
		{name: "unavailable main", main: "absent/model", want: "main model absent/model: not available"},
		{name: "main metadata", main: "fixture-model", want: "main model fixture-model: Awaiting model metadata"},
		{name: "unreviewed Guardian", main: "moonshotai/Kimi-K3", flags: []string{"--guardian-model", "nvidia/Nemotron-3_5-Lightning"}, want: "Guardian model nvidia/Nemotron-3_5-Lightning: No reviewed eligibility for the Codex Guardian role"},
		{name: "unavailable default", main: "moonshotai/Kimi-K3", catalog: `{"data":[{"id":"moonshotai/Kimi-K3"}]}`, want: "Guardian model zai-org/GLM-5.3-Flash: not available"},
		{name: "unavailable override", main: "moonshotai/Kimi-K3", flags: []string{"--guardian-model", "absent/model"}, want: "Guardian model absent/model: not available"},
		{name: "Guardian metadata", main: "moonshotai/Kimi-K3", flags: []string{"--guardian-model", "fixture-model"}, want: "Guardian model fixture-model: Awaiting model metadata"},
		{name: "empty Guardian", main: "moonshotai/Kimi-K3", flags: []string{"--guardian-model", ""}, want: "valid model ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, capture := desktopFixture(t, "normal")
			app, _ := adapterFixture(t, nil, nil)
			if tc.catalog != "" {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.catalog) }))
				defer server.Close()
				app.Endpoint = server.URL
			}
			args := append([]string{"launch", "codex-desktop", "--app-bundle", bundle, "--model", tc.main, "--allow-unverified"}, tc.flags...)
			if err := app.Run(args); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if _, err := os.Stat(capture); !os.IsNotExist(err) {
				t.Fatal("invalid selection started target")
			}
		})
	}
}

func TestDesktopNamingAndGuardianLanesRemainScoped(t *testing.T) {
	bundle, capture := desktopFixture(t, "ignore")
	var upstream atomic.Int32
	app, output := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { upstream.Add(1); io.WriteString(w, "ok") }, nil)
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "deepseek-ai/DeepSeek-V4.1-Flash")
	for _, tc := range []struct{ name, body, want string }{
		{"malformed model", `{"model":"deepseek-ai/DeepSeek-V4.1-Flash","model":123,"input":[]}`, "ambiguous or invalid request object"},
		{"changed review", strings.Replace(strings.Replace(guardianRequestFixture(), "moonshotai/Kimi-K3", "zai-org/GLM-5.3-Flash", 1), `"strict":false`, `"strict":true`, 1), "unsupported"},
		{"wrong reviewer", guardianRequestFixture(), "unsupported Guardian"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), tc.body)
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 400 || !strings.Contains(string(body), tc.want) {
				t.Fatalf("unexpected lane response: %d %s", response.StatusCode, body)
			}
		})
	}
	for _, model := range []string{"deepseek-ai/DeepSeek-V4.1-Flash", "moonshotai/Kimi-K3"} {
		body, err := os.ReadFile("testdata/desktop-luna6-title-request.json")
		if err != nil {
			t.Fatal(err)
		}
		body = []byte(strings.Replace(string(body), `"model": "gpt-6-luna"`, `"model": "`+model+`"`, 1))
		response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), string(body))
		data, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 400 || !strings.Contains(string(data), "automatic title generation is unavailable") {
			t.Fatalf("unsupported naming escaped: %s", data)
		}
	}
	stop()
	if upstream.Load() != 0 || !strings.Contains(output.String(), "Naming: nvidia/Nemotron-3_5-Lightning") {
		t.Fatal("unsupported lane reached provider or naming limitation was hidden")
	}
}

func TestDesktopRejectsChangedReviewEvenWhenItTargetsMain(t *testing.T) {
	for _, guardian := range []string{"zai-org/GLM-5.3-Flash", "moonshotai/Kimi-K3"} {
		t.Run(guardian, func(t *testing.T) {
			bundle, capture := desktopFixture(t, "ignore")
			var upstream atomic.Int32
			app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { upstream.Add(1) }, nil)
			child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "zai-org/GLM-5.3-Flash", "--guardian-model", guardian)
			for _, change := range [][2]string{{`"strict":false`, `"strict":true`}, {`"name":"view_image"`, `"name":"new_review_tool"`}, {`"outcome"`, `"new_outcome"`}} {
				body := strings.ReplaceAll(guardianRequestFixture(), "moonshotai/Kimi-K3", "zai-org/GLM-5.3-Flash")
				body = strings.ReplaceAll(body, change[0], change[1])
				response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), body)
				data, _ := io.ReadAll(response.Body)
				response.Body.Close()
				if response.StatusCode != 400 || !strings.Contains(string(data), "unsupported desktop approval review") {
					t.Errorf("changed review admitted: %d %s", response.StatusCode, data)
				}
			}
			stop()
			if upstream.Load() != 0 {
				t.Fatal("changed review contract reached provider")
			}
		})
	}
}

func TestDesktopMainStructuredOutcomeRemainsAnOrdinaryRequest(t *testing.T) {
	bundle, capture := desktopFixture(t, "ignore")
	const body = `{"model":"zai-org/GLM-5.3-Flash","input":[],"text":{"format":{"type":"json_schema","strict":true,"schema":{"type":"object","properties":{"outcome":{"type":"string"}},"required":["outcome"]}}}}`
	var calls atomic.Int32
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if string(data) != body {
			t.Error("ordinary main schema changed")
		}
		calls.Add(1)
		io.WriteString(w, "ok")
	}, nil)
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "zai-org/GLM-5.3-Flash")
	response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), body)
	response.Body.Close()
	stop()
	if response.StatusCode != 200 || calls.Load() != 1 {
		t.Fatal("ordinary structured output was mistaken for review")
	}
}

func TestDesktopUnavailableMainExplainsRecovery(t *testing.T) {
	bundle, capture := desktopFixture(t, "ignore")
	var calls atomic.Int32
	app, output := adapterFixture(t, nil, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			io.WriteString(w, `{"data":[{"id":"deepseek-ai/DeepSeek-V4.1-Flash"},{"id":"zai-org/GLM-5.3-Flash"}]}`)
			return
		}
		calls.Add(1)
	}))
	defer server.Close()
	app.Endpoint = server.URL
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "deepseek-ai/DeepSeek-V4.1-Flash")
	for _, model := range []string{"zai-org/GLM-5.3", "fixture-model", "gpt-no-longer-installed"} {
		response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), `{"model":"`+model+`","input":[]}`)
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != http.StatusBadRequest || calls.Load() != 0 {
			t.Fatalf("unavailable model escaped: %d %s", response.StatusCode, body)
		}
		if !strings.Contains(string(body), "selected model is unavailable in this launch catalog") || !strings.Contains(string(body), "select an available model") {
			t.Fatalf("missing recovery instructions: %s", body)
		}
	}
	stop()
	if !strings.Contains(output.String(), "relaunch to refresh the catalog") {
		t.Fatal("missing availability recovery notice")
	}
}

func TestDesktopBundledEngineResumesRecordedMainWithAnyLaunchDefault(t *testing.T) {
	// Cover a recorded main that is also Guardian and a different supported main.
	for _, recorded := range []string{"zai-org/GLM-5.3-Flash", "zai-org/GLM-5.3"} {
		t.Run(recorded, func(t *testing.T) { desktopRecordedMainRoundTrip(t, recorded) })
	}
}

func desktopRecordedMainRoundTrip(t *testing.T, recorded string) {
	installed := os.Getenv("TOFA_TEST_DESKTOP_ENGINE")
	if installed == "" {
		t.Skip("set TOFA_TEST_DESKTOP_ENGINE")
	}
	bundle, capture := desktopFixture(t, "ignore")
	engine := filepath.Join(bundle, "Contents/Resources/codex")
	if err := os.Remove(engine); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(installed, engine); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Model string }
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != recorded {
			t.Error("conversation identity changed")
		}
		calls.Add(1)
		emitFixtureResponse(w, fixtureMessage("Retained conversation."))
	}, nil)
	var id string
	for index, main := range []string{recorded, "deepseek-ai/DeepSeek-V4.1-Flash", recorded} {
		child, stop := liveDesktopFixture(t, app, bundle, capture, "--evaluation-observer", legacyProxyObserver(t), "--model", main)
		e := openDesktopEngine(t, child)
		var thread map[string]any
		if index == 0 {
			thread = e.call("thread/start", map[string]any{"cwd": child.Cwd, "approvalPolicy": "never", "sandbox": "read-only"})
			id = thread["thread"].(map[string]any)["id"].(string)
		} else {
			thread = e.call("thread/resume", map[string]any{"threadId": id, "model": nil, "modelProvider": nil})
		}
		if thread["model"] != recorded || thread["modelProvider"] != "nebius-tofa" {
			t.Fatal("resume changed recorded identity")
		}
		e.turnText(id, "completed", "Continue the recorded conversation")
		if index == 0 {
			e.call("thread/name/set", map[string]string{"threadId": id, "name": "Retained title"})
		}
		saved := e.call("thread/read", map[string]any{"threadId": id, "includeTurns": true})["thread"].(map[string]any)
		if saved["id"] != id || saved["name"] != "Retained title" || saved["cwd"] != child.Cwd || saved["modelProvider"] != "nebius-tofa" {
			t.Fatalf("wrong-main recovery changed conversation metadata: %v", saved)
		}
		e.close()
		stop()
		if err := os.Remove(capture); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("recorded model did not receive all turns: %d", calls.Load())
	}
}

func TestDesktopOrdinaryRecoveryGuidanceSupportsSelectedMain(t *testing.T) {
	bundle, _ := desktopFixture(t, "normal")
	app, _ := adapterFixture(t, nil, nil)
	args := []string{"launch", "codex-desktop", "--app-bundle", bundle, "--model", "deepseek-ai/DeepSeek-V4.1-Flash", "--allow-unverified"}
	if err := app.Run(args); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("HOME"), ".codex", "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Relaunch through tofa with any default main model") {
		t.Fatalf("ordinary-mode guidance is tied to a different main: %s", data)
	}
	// An older launch's exactly owned inactive entry remains accepted. Avoid
	// migrating unrelated settings or accepting an arbitrary provider override.
	const current = "Token Factory is unavailable in ordinary mode. Relaunch through tofa with any default main model, then reopen this conversation; choosing GPT does not migrate its provider."
	for _, legacy := range []string{
		"Token Factory is unavailable in ordinary mode. Relaunch through tofa with --model moonshotai/Kimi-K3 --allow-unverified; choosing GPT does not migrate this conversation.",
		"Token Factory is unavailable in ordinary mode. Relaunch through tofa with the conversation's original main model: --model ID --allow-unverified; choosing GPT does not migrate this conversation.",
	} {
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), current, legacy, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := app.Run(args); err != nil {
			t.Fatalf("legacy owned provider refused: %v", err)
		}
	}
}

func TestDesktopFrozenProjectCatalogAndAdmission(t *testing.T) {
	rows := reviewedModelCoverage(t)
	var project []map[string]string
	for _, row := range rows {
		project = append(project, map[string]string{"id": row.ID})
	}
	bundle, capture := desktopFixture(t, "ignore")
	app, out := adapterFixture(t, nil, nil)
	var catalogRequests, dispatches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			catalogRequests.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"data": project})
			return
		}
		dispatches.Add(1)
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	app.Endpoint = server.URL
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "zai-org/GLM-5.3")
	if catalogRequests.Load() != 1 {
		t.Errorf("fetched project %d times", catalogRequests.Load())
	}
	data, err := os.ReadFile(child.CatalogPath)
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct{ Models []struct{ Slug string } }
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	present := map[string]bool{}
	for _, entry := range catalog.Models {
		present[entry.Slug] = true
	}
	if len(present) != 22 || !present["gpt-6-astra"] {
		t.Errorf("expected 21 Token Factory mains and native descriptor: %v", present)
	}
	token := desktopInferenceToken(t, child)
	for _, row := range rows {
		ready := row.Codex == "Ready"
		if present[row.ID] != ready {
			t.Errorf("catalog mismatch for %s", row.ID)
		}
		before := dispatches.Load()
		response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], token, `{"model":"`+row.ID+`","input":[]}`)
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if ready && (response.StatusCode != 200 || dispatches.Load() != before+1) || !ready && (response.StatusCode != 400 || dispatches.Load() != before) {
			t.Errorf("unexpected admission for %s: %d %s", row.ID, response.StatusCode, body)
		}
	}
	stop()
	if !strings.Contains(out.String(), "21 Ready, 4 Unavailable") || !strings.Contains(out.String(), "tofa models --target codex-desktop") || strings.Contains(out.String(), "Desktop model unavailable:") {
		t.Errorf("unexpected readiness output: %s", out)
	}
}

func TestScopedNamingDisableDeclinesOnlyAutomaticTitle(t *testing.T) {
	tofa.SetTestModelDisables(t, `[{"id":"nvidia/Nemotron-3_5-Lightning","target":"codex-desktop","role":"naming","reason":"Naming temporarily unavailable"}]`)
	bundle, capture := desktopFixture(t, "ignore")
	var calls atomic.Int32
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, "ok") }, nil)
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "nvidia/Nemotron-3_5-Lightning")
	defer stop()
	raw, err := os.ReadFile("testdata/desktop-luna6-title-request.json")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, token := child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child)
	rejected := adapterRequest(t, endpoint, token, string(raw))
	message, _ := io.ReadAll(rejected.Body)
	rejected.Body.Close()
	if rejected.StatusCode != 400 || !strings.Contains(string(message), "Naming temporarily unavailable") || calls.Load() != 0 {
		t.Fatalf("title response %d %s; calls=%d", rejected.StatusCode, message, calls.Load())
	}
	accepted := adapterRequest(t, endpoint, token, `{"model":"nvidia/Nemotron-3_5-Lightning","input":[]}`)
	accepted.Body.Close()
	if accepted.StatusCode != 200 || calls.Load() != 1 {
		t.Fatalf("main dispatch %d; calls=%d", accepted.StatusCode, calls.Load())
	}
}

func TestUnavailableTokenFactorySlugCannotResumeOnNativeService(t *testing.T) {
	tofa.SetTestModelDisables(t, `[{"id":"moonshotai/Kimi-K3","role":"main","reason":"Pending service repair"},{"id":"gpt-6-astra","reason":"Token Factory entry paused"}]`)
	tofa.SetTestNamingMetadata(t, "function_calling", false)
	bundle, capture := desktopFixture(t, "ignore")
	catalog := `{"models":[{"slug":"moonshotai/Kimi-K3","display_name":"Native Kimi"},{"slug":"zai-org/GLM-5.4","display_name":"Native GLM"},{"slug":"nvidia/Nemotron-3_5-Lightning","display_name":"Native Lightning"},{"slug":"gpt-6-astra","display_name":"Astra"}]}`
	if err := os.WriteFile(filepath.Join(bundle, "Contents/Resources/native-catalog.json"), []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	var nativeCalls, tfCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nativeCalls.Add(1) }))
	defer server.Close()
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { tfCalls.Add(1) }, nil)
	nativeURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	app.HTTP.Transport = nativeFixtureTransport{nativeURL, http.DefaultTransport}
	child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "zai-org/GLM-5.3")
	defer stop()
	nativeDescriptors, err := os.ReadFile(child.CatalogPath)
	if err != nil || !strings.Contains(string(nativeDescriptors), "Native Kimi (ChatGPT)") {
		t.Fatal("native descriptor was lost", err)
	}
	token := desktopInferenceToken(t, child)
	for _, tc := range []struct {
		id     string
		mixed  bool
		status int
		reason string
	}{
		{"moonshotai/Kimi-K3", true, 400, "Pending service repair"},
		{"moonshotai/Kimi-K3", false, 400, "Pending service repair"},
		{"zai-org/GLM-5.4", true, 400, "not available in this project's catalog"},
		{"zai-org/GLM-5.4", false, 400, "not available in this project's catalog"},
		{"nvidia/Nemotron-3_5-Lightning", true, 400, "incompatible model metadata"},
		{"nvidia/Nemotron-3_5-Lightning", false, 400, "incompatible model metadata"},
		{"gpt-6-astra", true, 200, ""},
	} {
		request, err := http.NewRequest("POST", child.Env["TOFA_DESKTOP_CONTEXT"]+"/responses", strings.NewReader(`{"model":"`+tc.id+`","stream":true,"input":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		if tc.mixed {
			request.Header.Set("X-TOFA-Launch", token)
			request.Header.Set("Authorization", "Bearer synthetic-native")
		} else {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != tc.status || tc.status == 400 && (!strings.Contains(string(raw), tc.reason) || !strings.Contains(string(raw), tc.id) || nativeCalls.Load() != 0 || tfCalls.Load() != 0) {
			t.Errorf("model %s mixed=%t response %d %s; native=%d tf=%d", tc.id, tc.mixed, response.StatusCode, raw, nativeCalls.Load(), tfCalls.Load())
		}
	}
	if nativeCalls.Load() != 1 || tfCalls.Load() != 0 {
		t.Errorf("unexpected dispatch native=%d tf=%d", nativeCalls.Load(), tfCalls.Load())
	}
}

func TestDesktopNamingRequiresCurrentReviewedRoleAndCapabilities(t *testing.T) {
	for field, value := range map[string]any{"": nil, "codex_naming": false, "function_calling": false, "output_modalities": []string{"image"}} {
		t.Run("revoked "+field, func(t *testing.T) {
			tofa.SetTestNamingMetadata(t, field, value)
			bundle, capture := desktopFixture(t, "ignore")
			var calls atomic.Int32
			app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }, nil)
			child, stop := liveDesktopFixture(t, app, bundle, capture, "--model", "zai-org/GLM-5.3")
			defer stop()
			raw, err := os.ReadFile("testdata/desktop-luna6-title-request.json")
			if err != nil {
				t.Fatal(err)
			}
			response := adapterRequest(t, child.Env["TOFA_DESKTOP_CONTEXT"], desktopInferenceToken(t, child), string(raw))
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 400 || !strings.Contains(string(body), "naming model nvidia/Nemotron-3_5-Lightning") || calls.Load() != 0 {
				t.Errorf("naming dispatched %d times, status %d: %s", calls.Load(), response.StatusCode, body)
			}
		})
	}
}
