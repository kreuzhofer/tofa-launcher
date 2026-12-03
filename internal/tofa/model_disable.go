package tofa

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type modelDisable struct {
	ID     string `json:"id"`
	Target string `json:"target,omitempty"`
	Route  string `json:"route,omitempty"`
	Role   string `json:"role,omitempty"`
	Reason string `json:"reason"`
}

func (rule *modelDisable) UnmarshalJSON(data []byte) error {
	// A misspelt scope could otherwise turn a narrow disable into a global one.
	type plain modelDisable
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*plain)(rule))
}

func (rule modelDisable) validate() error {
	if !validText(rule.ID, 512) {
		return fmt.Errorf("invalid model disable ID %q", rule.ID)
	}
	if strings.TrimSpace(rule.Reason) == "" || strings.IndexFunc(rule.Reason, unicode.IsControl) >= 0 {
		return fmt.Errorf("model disable for %s requires a readable reason", rule.ID)
	}
	if !slices.Contains([]string{"", "codex", "codex-desktop", "claude", "claude-desktop"}, rule.Target) ||
		!slices.Contains([]string{"", "adapted", "direct", "relay"}, rule.Route) ||
		!slices.Contains([]string{"", "main", "guardian", "naming"}, rule.Role) {
		return fmt.Errorf("invalid target, route or role in model disable for %s", rule.ID)
	}
	return nil
}

func (registry modelRegistry) disableReason(id, target, route, role string) string {
	for _, rule := range registry.Disables {
		if rule.ID == id && (rule.Target == "" || rule.Target == target) && (rule.Route == "" || rule.Route == route) && (rule.Role == "" || rule.Role == role) {
			return rule.Reason
		}
	}
	return ""
}
