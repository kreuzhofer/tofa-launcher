package tofa_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCodexInventoryAgreesWithScriptedLaunch(t *testing.T) {
	rows := reviewedModelCoverage(t)
	var project []map[string]string
	for _, row := range rows {
		project = append(project, map[string]string{"id": row.ID})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": project})
	}))
	defer server.Close()
	for _, route := range []string{"adapted", "direct"} {
		t.Run(route, func(t *testing.T) {
			app, out := adapterFixture(t, nil, nil)
			app.Endpoint = server.URL
			flags := []string{}
			if route == "direct" {
				flags = []string{"--direct"}
			}
			if err := app.Run(append([]string{"models", "--target", "codex"}, flags...)); err != nil {
				t.Fatal(err)
			}
			inventory := out.String()
			guardian := "zai-org/GLM-5.3-Flash"
			if route == "direct" {
				guardian = "native reviewer selection"
			}
			for _, assumption := range []string{route, runtime.GOOS + "/" + runtime.GOARCH, guardian} {
				if !strings.Contains(inventory, assumption) {
					t.Errorf("missing %s in inventory", assumption)
				}
			}
			for _, row := range rows {
				t.Run(row.ID, func(t *testing.T) {
					want := row.Codex
					if want == "Ready" {
						want = "Experimental"
						qualified := map[string][]string{
							"darwin/arm64":  {"zai-org/GLM-5.3", "moonshotai/Kimi-K3"},
							"windows/arm64": {"moonshotai/Kimi-K3"},
							"windows/amd64": {"moonshotai/Kimi-K3"},
						}
						if route == "adapted" && slices.Contains(qualified[runtime.GOOS+"/"+runtime.GOARCH], row.ID) {
							want = "Supported"
						}
					}
					if !strings.Contains(inventory, row.ID+"\t"+want+"\t") {
						t.Fatalf("inventory did not report %s", want)
					}
					launched := false
					app.RunClient = func(args, env []string) error {
						launched = true
						var path string
						for _, arg := range args {
							if raw, ok := strings.CutPrefix(arg, "model_catalog_json="); ok {
								path, _ = strconv.Unquote(raw)
							}
						}
						data, err := os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						var catalog struct{ Models []struct{ Slug string } }
						if err := json.Unmarshal(data, &catalog); err != nil {
							t.Fatal(err)
						}
						var ids []string
						for _, entry := range catalog.Models {
							ids = append(ids, entry.Slug)
						}
						expected := []string{row.ID}
						if route == "adapted" && row.ID != guardian {
							expected = append(expected, guardian)
						}
						if !slices.Equal(ids, expected) {
							t.Errorf("catalog %v, want %v", ids, expected)
						}
						return nil
					}
					out.Reset()
					err := app.Run(append([]string{"launch", "codex", "--model", row.ID}, flags...))
					if row.Codex == "Ready" {
						if err != nil || !launched || !strings.Contains(out.String(), "Status: "+strings.ToLower(want)) {
							t.Fatalf("launch %v, output %s", err, out)
						}
					} else if err == nil || launched || !strings.Contains(inventory, row.ID+"\tUnavailable\t"+strings.TrimPrefix(err.Error(), "main model "+row.ID+": ")) {
						t.Fatalf("wrong rejection: %v", err)
					}
				})
			}
		})
	}
}

func TestReviewedMainCoverageKeepsOriginalGuardianMembership(t *testing.T) {
	baseline := readCoverage(t, "testdata/model-audit-2026-12-03.tsv")
	var project []map[string]string
	for _, row := range baseline {
		project = append(project, map[string]string{"id": row.ID})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": project})
	}))
	defer server.Close()
	app, _ := adapterFixture(t, nil, nil)
	app.Endpoint = server.URL
	for _, row := range baseline {
		started := false
		app.RunClient = func(args, env []string) error { started = true; return nil }
		err := app.Run([]string{"launch", "codex", "--model", "zai-org/GLM-5.3-Flash", "--guardian-model", row.ID})
		if row.Codex == "Ready" {
			if err != nil || !started {
				t.Errorf("previously reviewed Guardian %s rejected: %v", row.ID, err)
			}
		} else if err == nil || started || !strings.Contains(err.Error(), "Guardian model "+row.ID+":") {
			t.Errorf("unreviewed Guardian %s: started=%v, err=%v", row.ID, started, err)
		}
	}
}

func TestCodexAdapterEnforcesLaunchRoles(t *testing.T) {
	var calls atomic.Int32
	app, _ := adapterFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }, func(endpoint, token string) error {
		for _, tc := range []struct {
			name, body string
			status     int
		}{
			{"main", `{"model":"moonshotai/Kimi-K3","input":[]}`, 200},
			{"guardian", strings.Replace(guardianRequestFixture(), "moonshotai/Kimi-K3", "zai-org/GLM-5.3-Flash", 1), 200},
			{"main as reviewer", guardianRequestFixture(), 400},
			{"changed review dispatched to main", strings.Replace(guardianRequestFixture(), `"tool_choice":"auto"`, `"tool_choice":"none"`, 1), 400},
			{"guardian as main", `{"model":"zai-org/GLM-5.3-Flash","input":[]}`, 400},
			{"unselected", `{"model":"zai-org/GLM-5.3","input":[]}`, 400},
			{"unknown", `{"model":"fixture-model","input":[]}`, 400},
			{"missing model", `{"input":[]}`, 400},
		} {
			before := calls.Load()
			r := adapterRequest(t, endpoint, token, tc.body)
			r.Body.Close()
			if r.StatusCode != tc.status || (calls.Load() != before) != (tc.status == 200) {
				t.Errorf("%s returned %d and dispatched %d times", tc.name, r.StatusCode, calls.Load()-before)
			}
		}
		return nil
	})
	runAdapted(t, app)
}
