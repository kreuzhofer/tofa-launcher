package tofa

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDedicatedSelectionKeepsDeploymentIdentityAndMainRole(t *testing.T) {
	const base = "moonshotai/Kimi-K3.1-Pro"
	const key = "dedicated/kimi-test"
	ep := dedicatedEndpoint{Name: "Kimi team", ModelName: base, Region: "us-north1", RoutingKey: key, Enabled: true}
	ep.Deployment.Readiness = "ready"
	ep.templateBase = base
	ep.contextLimit = 1048000
	ep.useCases = []string{"text", "image", "responses_api", "function_calling"}
	for _, target := range inventoryTargets {
		if targetPlatformReason(context.Background(), target) != "" {
			continue
		}
		route, _ := defaultInventoryRoute(target)
		inventory, err := resolveModelInventory(context.Background(), []Model{{ID: key, Dedicated: &ep}}, target, route, "")
		if err != nil {
			t.Fatal(err)
		}
		choice, err := inventory.require("main", key)
		if err != nil || choice.identity != key || choice.status == "supported" {
			t.Fatalf("%s: %+v %v", target, choice, err)
		}
		if got := inventory.modelEndpoint(key, Endpoint); got != "https://api.tokenfactory.us-north1.nebius.com/v1" {
			t.Fatal(got)
		}
		if inventory.modelEndpoint(defaultGuardianModel, Endpoint) != Endpoint {
			t.Fatal("guardian moved off its public provider")
		}
		if _, err := inventory.require("Guardian", key); err == nil {
			t.Fatal("dedicated Guardian admitted")
		}
	}
	ep.Deployment.Readiness = "not_ready"
	inventory, _ := resolveModelInventory(context.Background(), []Model{{ID: key, Dedicated: &ep}}, "codex", "adapted", "")
	if _, err := inventory.require("main", key); err == nil {
		t.Fatal("unready endpoint admitted")
	}
}

type dedicatedRoundTrip func(*http.Request) (*http.Response, error)

func (f dedicatedRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDedicatedResponsesProxyUsesRegionalHostAndExactKey(t *testing.T) {
	const id = "dedicated/kimi-test"
	for _, target := range []string{"codex", "codex-desktop"} {
		t.Run(target, func(t *testing.T) {
			ep := &dedicatedEndpoint{Region: "us-north1", RoutingKey: id}
			inv := modelInventory{target: target, choices: []pickerChoice{{identity: id}}, dedicated: map[string]*dedicatedEndpoint{id: ep}}
			calls := make(chan string, 1)
			app := App{Out: io.Discard, HTTP: &http.Client{Transport: dedicatedRoundTrip(func(r *http.Request) (*http.Response, error) {
				var payload struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					return nil, err
				}
				calls <- r.URL.String() + " " + payload.Model + " " + r.Header.Get("Authorization")
				return &http.Response{Request: r, StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})}}
			a, err := app.startAdapter(context.Background(), "project", "fixture-key", id, inv)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			req, _ := http.NewRequest("POST", a.endpoint+"/responses", strings.NewReader(`{"model":"dedicated/kimi-test","input":"hello"}`))
			req.Header.Set("Authorization", "Bearer "+a.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			if got := <-calls; got != "https://api.tokenfactory.us-north1.nebius.com/v1/responses?ai_project_id=project dedicated/kimi-test Bearer fixture-key" {
				t.Fatal(got)
			}
		})
	}
}

func TestDedicatedDiscoveryMatchesTheExactTemplateAndFlavor(t *testing.T) {
	const key = "dedicated/deepseek"
	app := App{DiscoverDedicated: true, Out: io.Discard, HTTP: &http.Client{Transport: dedicatedRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.URL.Query().Get("ai_project_id") != "project" {
			t.Fatal("missing discovery credentials")
		}
		var body string
		switch r.URL.Path {
		case "/v1/models":
			body = `{"data":[]}`
		case "/v0/dedicated_endpoints":
			body = `{"data":[{"name":"Team","routing_key":"dedicated/deepseek","model_name":"DeepSeek Display Name","flavor_name":"base","region":"us-north1","enabled":true,"deployment":{"readiness":"ready","status":"running"}}]}`
		case "/v0/dedicated_endpoints/templates":
			body = `{"data":[{"name":"DeepSeek Display Name","metadata":{"context_window_k":1048,"huggingface_url":"https://huggingface.co/deepseek-ai/DeepSeek-V4.1-Flash-1017"},"flavors":{"base":{"use_cases":["text","function_calling","responses_api"]},"other":{"use_cases":["image"]}}}]}`
		default:
			t.Fatalf("unexpected discovery path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	models, err := app.models("project", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := resolveModelInventory(context.Background(), models, "codex", "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inv.require("main", key); err != nil {
		t.Fatal(err)
	}
	meta := inv.registry.Models[key]
	if meta.Context != 1048000 || len(meta.Modalities) != 1 || meta.Modalities[0] != "text" {
		t.Fatalf("incorrect dedicated metadata: %+v", meta)
	}
}
