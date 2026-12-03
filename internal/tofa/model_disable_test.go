package tofa

import (
	"encoding/json"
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
