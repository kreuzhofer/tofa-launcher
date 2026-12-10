package tofa

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
)

//go:embed assets/codex-prompt.md
var codexPrompt string

//go:embed assets/model-registry.json
var registrySnapshot []byte

type modelMetadata struct {
	CodexNaming              bool     `json:"codex_naming,omitempty"`
	CodexGuardian            bool     `json:"codex_guardian,omitempty"`
	ClaudeBundledTranslation bool     `json:"claude_bundled_translation,omitempty"`
	DisplayName              string   `json:"display_name"`
	Context                  int      `json:"context_window"`
	Modalities               []string `json:"input_modalities"`
	Outputs                  []string `json:"output_modalities,omitempty"`
	ClaudeAlias              string   `json:"claude_alias,omitempty"`
	Responses                bool     `json:"responses_api"`
	Tools                    bool     `json:"function_calling"`
}

var errAwaitingMetadata = errors.New("Awaiting model metadata")

type modelRegistry struct {
	Disables []modelDisable           `json:"disables,omitempty"`
	Models   map[string]modelMetadata `json:"models"`
}

func bundledModelRegistry() (modelRegistry, error) {
	var registry modelRegistry
	fields, err := routingObject(registrySnapshot)
	if err != nil {
		return registry, errors.New("invalid bundled model registry")
	}
	for key := range fields {
		switch key {
		case "models", "source", "disables":
		default:
			return registry, fmt.Errorf("unknown bundled model registry field %q", key)
		}
	}
	if raw, ok := fields["disables"]; ok {
		if err := json.Unmarshal(raw, &registry.Disables); err != nil || registry.Disables == nil {
			return registry, errors.New("invalid bundled model disables")
		}
	}
	if err := json.Unmarshal(fields["models"], &registry.Models); err != nil || registry.Models == nil {
		return registry, errors.New("invalid bundled model registry")
	}
	for _, rule := range registry.Disables {
		if err := rule.validate(); err != nil {
			return registry, err
		}
	}
	return registry, nil
}

func metadataFor(identity string) (modelMetadata, error) {
	registry, err := bundledModelRegistry()
	if err != nil {
		return modelMetadata{}, err
	}
	return registry.codexMetadata(identity)
}

func (registry modelRegistry) codexMetadata(identity string) (modelMetadata, error) {
	candidate, known := registry.Models[identity]
	if !known {
		return candidate, errAwaitingMetadata
	}
	switch {
	case !candidate.Responses:
		return candidate, errors.New("incompatible model metadata: missing Responses API support for Codex")
	case !candidate.Tools:
		return candidate, errors.New("incompatible model metadata: missing function calling for Codex")
	case !slices.Contains(candidate.Modalities, "text"):
		return candidate, errors.New("incompatible model metadata: missing text input for Codex")
	case candidate.Context <= 4096:
		return candidate, errors.New("incompatible model metadata: Codex requires a context window above 4096 tokens")
	case candidate.DisplayName == "":
		return candidate, errors.New("incompatible model metadata: missing display name")
	}
	for _, modality := range candidate.Modalities {
		if modality != "text" && modality != "image" {
			return candidate, errors.New("incompatible model input modality")
		}
	}
	return candidate, nil
}

func (inventory modelInventory) prepareModelCatalog(model string) (string, error) {
	guardian := inventory.guardian
	identities := []string{model}
	if guardian != "" && guardian != model {
		identities = append(identities, guardian)
	}
	entries := []any{}
	for _, identity := range identities {
		reviewer := ""
		if identity == model {
			reviewer = guardian
		}
		entry, err := inventory.registry.modelCatalogEntry(identity, reviewer)
		if err != nil {
			return "", err
		}
		if identity != model {
			if _, err := inventory.require("main", identity); err != nil {
				entry["visibility"] = "hide"
			}
		}
		entries = append(entries, entry)
	}
	return writeModelCatalog(entries, "")
}

func (registry modelRegistry) modelCatalogEntry(identity, guardian string) (map[string]any, error) {
	candidate, err := registry.codexMetadata(identity)
	if err != nil {
		return nil, err
	}
	entry := map[string]any{
		"slug":                                 identity,
		"display_name":                         candidate.DisplayName + " (Token Factory)",
		"description":                          "Bundled provider metadata; experimental Codex integration",
		"supported_reasoning_levels":           []any{},
		"shell_type":                           "unified_exec",
		"visibility":                           "list",
		"supported_in_api":                     true,
		"priority":                             0,
		"include_apps_usage_instructions":      false,
		"supports_reasoning_summary_parameter": false,
		"support_verbosity":                    false,
		"truncation_policy":                    map[string]any{"mode": "bytes", "limit": 10000},
		"context_window":                       candidate.Context,
		"max_context_window":                   candidate.Context,
		"effective_context_window_percent":     95,
		"experimental_supported_tools":         []any{},
		"input_modalities":                     candidate.Modalities,
		"model_messages":                       map[string]any{"instructions_template": codexPrompt},
	}
	if guardian != "" {
		entry["auto_review_model_override"] = guardian
	}
	return entry, nil
}

func writeModelCatalog(entries []any, dir string) (string, error) {
	catalog := map[string]any{"models": entries}
	data, err := json.Marshal(catalog)
	if err != nil {
		return "", errors.New("could not encode launch model catalog")
	}
	file, err := os.CreateTemp(dir, "tofa-model-catalog-*.json")
	if err != nil {
		return "", errors.New("could not create launch model catalog")
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		if err := os.Remove(file.Name()); err != nil {
			return "", errors.New("could not write or clean up launch model catalog at " + file.Name())
		}
		return "", errors.New("could not write launch model catalog")
	}
	return file.Name(), nil
}
