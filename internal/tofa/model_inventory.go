package tofa

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
)

type modelInventory struct {
	dedicated               map[string]*dedicatedEndpoint
	registry                modelRegistry
	target, route, guardian string
	choices                 []pickerChoice
	guardians               map[string]pickerChoice
	namingUnavailable       string
}

// Join the authorized project IDs to reviewed facts by exact ID. Main and
// Guardian choices have independent decisions, even when they share an ID.
func resolveModelInventory(ctx context.Context, models []Model, target, route, guardian string) (modelInventory, error) {
	inventory := modelInventory{target: target, route: route, guardian: guardian, guardians: make(map[string]pickerChoice)}
	registry, err := bundledModelRegistry()
	if err != nil {
		return inventory, err
	}
	inventory.registry = registry
	inventory.dedicated = make(map[string]*dedicatedEndpoint)
	if target == "codex-desktop" {
		inventory.namingUnavailable = registry.desktopNamingUnavailable(models)
		if reason := registry.disableReason(desktopNamingModel, target, route, "naming"); reason != "" {
			inventory.namingUnavailable = fmt.Sprintf("naming model %s: %s", desktopNamingModel, reason)
		}
	}
	platformReason := targetPlatformReason(ctx, target)
	if err := ctx.Err(); err != nil {
		return inventory, err
	}
	for _, model := range models {
		if ep := model.Dedicated; ep != nil {
			inventory.dedicated[model.ID] = ep
			registry.Models[model.ID] = ep.metadata(registry)
		}
		var choice pickerChoice
		if isClaudeTarget(target) {
			choice = registry.claudeChoice(model)
		} else {
			choice.identity = model.ID
			meta, err := registry.codexMetadata(model.ID)
			if err != nil {
				choice.disabled = err.Error()
			} else {
				choice.name = meta.DisplayName
			}
			guardianChoice := choice
			if guardianChoice.disabled == "" && !meta.CodexGuardian {
				guardianChoice.disabled = "No reviewed eligibility for the Codex Guardian role"
			}
			if reason := registry.disableReason(model.ID, target, route, "guardian"); reason != "" {
				guardianChoice.disabled = reason
			}
			inventory.guardians[model.ID] = guardianChoice
		}
		if ep := model.Dedicated; ep != nil {
			choice.name = ep.displayName()
			if why := ep.unavailable(); why != "" {
				choice.disabled = why
			}
			if why := registry.disableReason(ep.templateBase, target, route, "main"); why != "" {
				choice.disabled = why
			}
		}
		if reason := registry.disableReason(model.ID, target, route, "main"); reason != "" {
			choice.disabled = reason
		}
		if choice.disabled == "" {
			choice.disabled = platformReason
		}
		choice.status, err = selectionStatus(target, route, model.ID, guardian)
		if err != nil {
			return inventory, err
		}
		inventory.choices = append(inventory.choices, choice)
	}
	if guardian != "" {
		if _, err := inventory.require("Guardian", guardian); err != nil {
			for i := range inventory.choices {
				if inventory.choices[i].disabled == "" {
					inventory.choices[i].disabled = err.Error()
				}
			}
		}
	}
	return inventory, nil
}

func (inventory modelInventory) require(role, identity string) (pickerChoice, error) {
	var choice pickerChoice
	if role == "Guardian" {
		choice = inventory.guardians[identity]
	} else {
		for _, c := range inventory.choices {
			if c.identity == identity {
				choice = c
				break
			}
		}
	}
	if choice.identity == "" {
		return choice, fmt.Errorf("%s model %s: not available in this project's catalog", role, identity)
	}
	if choice.disabled != "" {
		return choice, fmt.Errorf("%s model %s: %s", role, identity, choice.disabled)
	}
	return choice, nil
}

func (inventory modelInventory) readyIDs() []string {
	var ids []string
	for _, choice := range inventory.choices {
		if choice.disabled == "" {
			ids = append(ids, choice.identity)
		}
	}
	return ids
}

func targetPlatformReason(ctx context.Context, target string) string {
	if target == "codex-desktop" {
		if err := validateDesktopPlatform(ctx); err != nil {
			return err.Error()
		}
	}
	if isClaudeTarget(target) && (runtime.GOOS != "darwin" || runtime.GOARCH != "arm64") {
		return "Experimental Claude launch requires macOS arm64"
	}
	return ""
}

func inventoryStatus(choice pickerChoice) (status, reason string) {
	if choice.disabled != "" {
		return "Unavailable", choice.disabled
	}
	if choice.status == "supported" {
		return "Supported", "Verified for this launch combination"
	}
	return "Experimental", "Eligible for this target and route. This combination has experimental status."
}

func printTargetInventory(out io.Writer, inventory modelInventory) error {
	var table strings.Builder
	guardian := inventory.guardian
	if inventory.route == "direct" {
		guardian = "native reviewer selection"
	}
	if inventory.route == "relay" {
		guardian = "not applicable"
	}
	fmt.Fprintf(&table, "Target: %s  Route: %s  Platform: %s/%s  Guardian: %s\n", inventory.target, inventory.route, runtime.GOOS, runtime.GOARCH, guardian)
	fmt.Fprintln(&table, "MODEL\tSTATUS\tREASON")
	for _, choice := range inventory.choices {
		status, reason := inventoryStatus(choice)
		fmt.Fprintf(&table, "%s\t%s\t%s\n", choice.identity, status, reason)
	}
	_, err := io.WriteString(out, table.String())
	return err
}
