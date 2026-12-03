package tofa

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
)

// SetTestModelDisables simulates a new launcher release with a reviewed policy.
func SetTestModelDisables(t *testing.T, rules string) {
	t.Helper()
	old := registrySnapshot
	var registry map[string]json.RawMessage
	if err := json.Unmarshal(old, &registry); err != nil {
		t.Fatal(err)
	}
	registry["disables"] = json.RawMessage(rules)
	data, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	registrySnapshot = data
	t.Cleanup(func() { registrySnapshot = old })
}

func TestBundledRegistryRejectsMalformedPolicy(t *testing.T) {
	original := registrySnapshot
	t.Cleanup(func() { registrySnapshot = original })
	for _, policy := range []string{
		`"disable":[{"id":"x","reason":"paused"}]`,
		`"disables":null`,
		`"disables":[{"id":"x","reason":"paused","role":null}]`,
		`"disables":[{"id":"x","reason":"paused","roles":"main"}]`,
	} {
		registrySnapshot = []byte(`{"models":{},` + policy + `}`)
		if _, err := bundledModelRegistry(); err == nil {
			t.Errorf("accepted malformed policy %s", policy)
		}
	}
}

func TestCatalogUsesResolvedRegistry(t *testing.T) {
	original := registrySnapshot
	t.Cleanup(func() { registrySnapshot = original })
	inventory, err := resolveModelInventory(context.Background(), []Model{{ID: "zai-org/GLM-5.3"}}, "codex", "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	registrySnapshot = []byte("{}")
	name, err := inventory.prepareModelCatalog("zai-org/GLM-5.3")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(name)
	data, err := os.ReadFile(name)
	if err != nil || !bytes.Contains(data, []byte("GLM-5.3 (Token Factory)")) {
		t.Fatalf("missing resolved catalog descriptor: %v", err)
	}
}

func SetTestNamingMetadata(t *testing.T, field string, value any) {
	t.Helper()
	old := registrySnapshot
	var source map[string]any
	if err := json.Unmarshal(old, &source); err != nil {
		t.Fatal(err)
	}
	models := source["models"].(map[string]any)
	if field == "" {
		delete(models, desktopNamingModel)
	} else {
		models[desktopNamingModel].(map[string]any)[field] = value
	}
	data, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	registrySnapshot = data
	t.Cleanup(func() { registrySnapshot = old })
}
