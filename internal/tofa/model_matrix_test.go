package tofa_test

import (
	"encoding/json"
	"errors"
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
		requests.Add(1)
		if r.URL.Path != "/models" || r.URL.Query().Get("ai_project_id") != "audit-project" {
			t.Errorf("unexpected request %s", r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer server.Close()
	app, out := adapterFixture(t, nil, nil)
	app.Endpoint = server.URL
	if err := app.Run([]string{"models", "--project-id", "audit-project"}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Errorf("fetched project %d times", requests.Load())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	headers := []string{"MODEL", "codex", "codex-desktop", "claude", "claude-desktop"}
	if !slices.Equal(strings.Split(lines[0], "\t"), headers) {
		t.Fatalf("wrong matrix header: %s", lines[0])
	}
	if len(lines) != len(rows)+1 {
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
			if row.ID == "moonshotai/Kimi-K3" && (macARM || runtime.GOOS == "windows" && runtime.GOARCH == "arm64") {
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
