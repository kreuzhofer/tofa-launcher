package tofa_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestModelMatrixShowsEachProjectIDAcrossAllFourTargets(t *testing.T) {
	rows := reviewedModelCoverage(t)
	const unknown = "moonshotai/Kimi-K3-new"
	rows = append(rows, auditRow{unknown, "Unavailable", "Unavailable"})
	var models []map[string]string
	for _, row := range rows {
		models = append(models, map[string]string{"id": row.ID})
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/dedicated_endpoints" {
			if r.URL.Query().Get("ai_project_id") != "audit-project" || r.Header.Get("Authorization") == "" {
				t.Error("missing scoped credentials")
			}
			io.WriteString(w, `{"data":[{"name":"Private model","model_name":"vendor/Base Model","routing_key":"dedicated/private","region":"us-north1","deployment":{"status":"starting","readiness":"not_ready"}}]}`)
			return
		}
		requests.Add(1)
		if r.URL.Path != "/models" || r.URL.Query().Get("ai_project_id") != "audit-project" {
			t.Errorf("unexpected request %s", r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer server.Close()
	app, out := adapterFixture(t, nil, nil)
	app.Endpoint = server.URL
	app.DiscoverDedicated = true
	if err := app.Run([]string{"models", "--project-id", "audit-project"}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Errorf("fetched project %d times", requests.Load())
	}
	matrix, dedicated, found := strings.Cut(out.String(), "Dedicated endpoints")
	if !found || !strings.Contains(dedicated, "Private model\tvendor/Base Model\tdedicated/private\tus-north1\tstarting\tnot_ready") {
		t.Fatalf("missing dedicated endpoint: %s", dedicated)
	}
	lines := strings.Split(strings.TrimSpace(matrix), "\n")
	headers := []string{"MODEL", "codex", "codex-desktop", "claude", "claude-desktop"}
	if !slices.Equal(strings.Split(lines[0], "\t"), headers) {
		t.Fatalf("wrong matrix header: %s", lines[0])
	}
	if len(lines) != len(rows)+2 {
		t.Fatalf("expected %d project rows, got %d", len(rows), len(lines)-1)
	}
	byID := map[string][]string{}
	for _, line := range lines[1:] {
		columns := strings.Split(line, "\t")
		byID[columns[0]] = columns[1:]
	}
	macARM := runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
	desktopReady := desktopPlatformAvailable(t)
	for _, row := range rows {
		cli, desktop, claude := "Unavailable", "Unavailable", "Unavailable"
		if row.Codex == "Ready" {
			cli = "Experimental"
			if desktopReady {
				desktop = "Experimental"
			}
			if row.ID == "zai-org/GLM-5.3" && macARM {
				cli = "Supported"
				if desktopReady {
					desktop = "Supported"
				}
			}
			if row.ID == "moonshotai/Kimi-K3" && (macARM || runtime.GOOS == "windows" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64")) {
				cli = "Supported"
			}
		}
		if row.Claude == "Ready" && macARM {
			claude = "Experimental"
		}
		want := []string{cli, desktop, claude, claude}
		if !slices.Equal(byID[row.ID], want) {
			t.Errorf("%s: got %v, want %v", row.ID, byID[row.ID], want)
		}
	}
	for _, target := range headers[1:] {
		out.Reset()
		if err := app.Run([]string{"models", "--target", target, "--project-id", "audit-project"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), unknown+"\tUnavailable\tAwaiting model metadata") {
			t.Errorf("%s lost unknown variant reason", target)
		}
	}
}

func TestModelMatrixSurfacesFailedProjectLookup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer server.Close()
	app, out := adapterFixture(t, nil, nil)
	app.Endpoint = server.URL
	app.DiscoverDedicated = true
	if err := app.Run([]string{"models"}); err == nil || !strings.Contains(err.Error(), "HTTP 503") || out.Len() != 0 {
		t.Fatalf("expected lookup error before matrix: err=%v, output=%s", err, out)
	}
}

type failedInventoryWriter struct{ err error }

func (writer failedInventoryWriter) Write([]byte) (int, error) { return 0, writer.err }

func TestTargetInventoryReturnsWriteError(t *testing.T) {
	app, _ := adapterFixture(t, nil, nil)
	fail := errors.New("output closed")
	app.Out = failedInventoryWriter{fail}
	if err := app.Run([]string{"models", "--target", "codex"}); !errors.Is(err, fail) {
		t.Fatalf("expected output error, got %v", err)
	}
}

func TestDedicatedInventoryReportsMalformedOrUnavailableEndpointList(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"forbidden", "", "HTTP 403", 403},
		{"missing data", "{}", "invalid dedicated endpoint inventory", 200},
		{"terminal control", `{"data":[{"routing_key":"dedicated/test","name":"bad\u001b[31m"}]}`, "invalid text", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/models" {
					io.WriteString(w, `{"data":[]}`)
					return
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			app, out := adapterFixture(t, nil, nil)
			app.Endpoint = server.URL
			app.DiscoverDedicated = true
			err := app.Run([]string{"models"})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(out.String(), "\x1b") {
				t.Fatalf("output %q, err %v", out.String(), err)
			}
		})
	}
}
