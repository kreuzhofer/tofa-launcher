package tofa_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestClaudeTargetInventoriesMatchFrozenProject(t *testing.T) {
	rows := reviewedModelCoverage(t)
	var models []map[string]string
	for _, row := range rows {
		models = append(models, map[string]string{"id": row.ID})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer server.Close()
	for _, target := range []string{"claude", "claude-desktop"} {
		t.Run(target, func(t *testing.T) {
			app, out := adapterFixture(t, nil, nil)
			app.Endpoint = server.URL
			if err := app.Run([]string{"models", "--target", target}); err != nil {
				t.Fatal(err)
			}
			seen := map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n")[2:] {
				cols := strings.Split(line, "\t")
				if len(cols) != 3 || cols[2] == "" {
					t.Fatalf("missing status or reason: %s", line)
				}
				seen[cols[0]] = cols[1]
			}
			if len(seen) != len(rows) {
				t.Fatalf("expected %d, got %d", len(rows), len(seen))
			}
			for _, row := range rows {
				want := row.Claude
				if want == "Ready" {
					want = "Experimental"
					if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
						want = "Unavailable"
					}
				}
				if seen[row.ID] != want {
					t.Errorf("%s = %s; want %s", row.ID, seen[row.ID], want)
				}
			}
		})
	}
}

func TestClaudeScriptedSelectionMatchesFrozenProject(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("Claude CLI requires Apple Silicon")
	}
	rows := reviewedModelCoverage(t)
	var models []map[string]string
	for _, row := range rows {
		models = append(models, map[string]string{"id": row.ID})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("unexpected inference request: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer server.Close()
	app, _ := adapterFixture(t, nil, nil)
	app.Endpoint = server.URL
	for _, row := range rows {
		launched := false
		app.RunClient = func(args, env []string) error { launched = true; return nil }
		err := app.Run([]string{"launch", "claude", "--model", row.ID})
		if row.Claude == "Ready" {
			if err != nil || !launched {
				t.Errorf("%s: launch failed: %v", row.ID, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), row.ID+": Claude requires a reviewed relay definition") || launched {
			t.Errorf("%s: expected unavailable reason before launch, got %v", row.ID, err)
		}
	}
}
