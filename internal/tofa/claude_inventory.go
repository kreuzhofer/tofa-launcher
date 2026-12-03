package tofa

import (
	"runtime"
	"slices"
	"strings"
)

func isClaudeTarget(target string) bool { return target == "claude" || target == "claude-desktop" }

func (registry modelRegistry) claudeChoice(model Model) pickerChoice {
	meta, known := registry.Models[model.ID]
	choice := pickerChoice{identity: model.ID, name: meta.DisplayName}
	switch {
	case !known:
		choice.disabled = errAwaitingMetadata.Error()
	case meta.ClaudeAlias == "" || !meta.Tools || !slices.Contains(meta.Modalities, "text") || !slices.Contains(meta.Outputs, "text"):
		choice.disabled = "Claude requires a reviewed relay definition with text input, text output and tool calling"
	case model.SupportedFeatures != nil && !slices.Contains(model.SupportedFeatures, "tools"):
		choice.disabled = "The project model does not declare tool calling"
	case model.Architecture != nil && model.Architecture.Modality != "":
		input, output, ok := strings.Cut(model.Architecture.Modality, "->")
		if !ok || !slices.Contains(strings.Split(input, "+"), "text") || !slices.Contains(strings.Split(output, "+"), "text") {
			choice.disabled = "Claude requires text input and text output"
		}
	}
	if choice.disabled == "" && (runtime.GOOS != "darwin" || runtime.GOARCH != "arm64") {
		choice.disabled = "Experimental Claude launch requires macOS arm64"
	}
	return choice
}
