package tofa_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/mod/semver"
)

type auditRow struct{ ID, Codex, Claude string }

func readCoverage(t *testing.T, path string) []auditRow {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comma = '\t'
	reader.FieldsPerRecord = 3
	records, err := reader.ReadAll()
	if err != nil || len(records) == 0 {
		t.Fatalf("invalid model audit: %v", err)
	}
	var rows []auditRow
	for _, fields := range records[1:] {
		for _, status := range fields[1:] {
			if status != "Ready" && status != "Unavailable" {
				t.Fatalf("unknown audited status %q for %s", status, fields[0])
			}
		}
		rows = append(rows, auditRow{fields[0], fields[1], fields[2]})
	}
	return rows
}

func reviewedModelCoverage(t *testing.T) []auditRow {
	t.Helper()
	rows := readCoverage(t, "testdata/model-audit-2026-12-03.tsv")
	reviewed := map[string]auditRow{}
	for _, updated := range readCoverage(t, "testdata/model-coverage-2026-12-03.tsv") {
		reviewed[updated.ID] = updated
	}
	for i, row := range rows {
		if updated, ok := reviewed[row.ID]; ok {
			rows[i] = updated
			delete(reviewed, row.ID)
		}
	}
	if len(reviewed) != 0 {
		t.Fatalf("coverage changes reference IDs outside the audit: %v", reviewed)
	}
	if len(rows) != 25 {
		t.Fatalf("expected 25 audited IDs, got %d", len(rows))
	}
	return rows
}

func desktopPlatformAvailable(t *testing.T) bool {
	t.Helper()
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return false
	}
	version, err := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	if err != nil {
		t.Fatal(err)
	}
	return semver.Compare("v"+strings.TrimSpace(string(version)), "v26.6.2") >= 0
}

func TestCodexDesktopTargetInventory(t *testing.T) {
	rows := reviewedModelCoverage(t)
	app, out := adapterFixture(t, nil, nil)
	models := []map[string]string{{"id": "deepseek-ai/DeepSeek-V4.1-Flash-1017-fast-new"}}
	for _, r := range rows {
		models = append(models, map[string]string{"id": r.ID})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ai_project_id") != "audit-project" {
			t.Error("wrong project")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer server.Close()
	app.Endpoint = server.URL
	if err := app.Run([]string{"models", "--project-id", "audit-project", "--target", "codex-desktop"}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{"adapted", runtime.GOOS + "/" + runtime.GOARCH, "zai-org/GLM-5.3-Flash"} {
		if !strings.Contains(out.String(), item) {
			t.Errorf("missing assumption %s", item)
		}
	}
	desktopReady := desktopPlatformAvailable(t)
	for _, r := range rows {
		want := r.Codex
		if want == "Ready" {
			want = "Experimental"
			if !desktopReady {
				want = "Unavailable"
			} else if r.ID == "zai-org/GLM-5.3" {
				want = "Supported"
			}
		}
		if !bytes.Contains(out.Bytes(), []byte(r.ID+"\t"+want+"\t")) {
			t.Errorf("missing %s %s", r.ID, want)
		}
	}
	if !strings.Contains(out.String(), "deepseek-ai/DeepSeek-V4.1-Flash-1017-fast-new\tUnavailable\tAwaiting model metadata") {
		t.Errorf("unknown variant reason missing: %s", out)
	}
}
