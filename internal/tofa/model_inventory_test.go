package tofa_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

type auditRow struct{ ID, Codex, Claude string }

func frozenModelAudit(t *testing.T) []auditRow {
	t.Helper()
	data, err := os.ReadFile("testdata/model-audit-2026-12-03.tsv")
	if err != nil {
		t.Fatal(err)
	}
	var rows []auditRow
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			t.Fatalf("invalid audit row %q", line)
		}
		rows = append(rows, auditRow{fields[0], fields[1], fields[2]})
	}
	if len(rows) != 25 {
		t.Fatalf("expected 25 audited IDs, got %d", len(rows))
	}
	return rows
}

func TestCodexDesktopTargetInventory(t *testing.T) {
	rows := frozenModelAudit(t)
	app, out := adapterFixture(t, nil, nil)
	var models []map[string]string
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
	for _, r := range rows {
		want := r.Codex
		if want == "Ready" {
			want = "Experimental"
			if r.ID == "zai-org/GLM-5.3" && runtime.GOOS+"/"+runtime.GOARCH == "darwin/arm64" {
				want = "Supported"
			}
		}
		if !bytes.Contains(out.Bytes(), []byte(r.ID+"\t"+want+"\t")) {
			t.Errorf("missing %s %s", r.ID, want)
		}
	}
	if !strings.Contains(out.String(), "deepseek-ai/DeepSeek-V4.1-Flash-1017-fast\tUnavailable\tAwaiting model metadata") {
		t.Errorf("unknown variant reason missing: %s", out)
	}
}
