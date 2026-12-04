package tofa

import (
	"context"

	"errors"
	"fmt"
	"io"
	"slices"

	"strings"
)

func (a *App) listModels(ctx context.Context, s Store, args []string) error {
	fs := flags("models")
	target := fs.String("target", "", "")
	project := fs.String("project-id", "", "")
	var guardian string
	fs.Func("guardian-model", "", func(id string) error {
		if !validText(id, 512) {
			return errors.New("Guardian requires a valid model ID")
		}
		guardian = id
		return nil
	})
	direct := fs.Bool("direct", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected models argument")
	}
	if *target != "" && !slices.Contains(inventoryTargets, *target) {
		return fmt.Errorf("unknown inventory target %q", *target)
	}
	route, defaultGuardian := defaultInventoryRoute(*target)
	if *direct {
		if *target != "codex" {
			return errors.New("--direct requires --target codex")
		}
		route = "direct"
	}
	if guardian != "" && (route != "adapted" || *target == "") {
		return errors.New("--guardian-model requires an adapted Codex target")
	}
	if !*direct && guardian == "" {
		guardian = defaultGuardian
	}
	c, key, err := s.Credentials()
	if err != nil {
		return err
	}
	if *project != "" {
		c.ProjectID = *project
	}
	if !validText(c.ProjectID, 256) {
		return errors.New("invalid project ID")
	}
	models, err := a.projectModels(c.ProjectID, key, true)
	if err != nil {
		return err
	}
	if *target != "" {
		inventory, err := resolveModelInventory(ctx, models, *target, route, guardian)
		if err != nil {
			return err
		}
		return printTargetInventory(a.Out, inventory)
	}
	if err := printModelMatrix(ctx, a.Out, models); err != nil {
		return err
	}
	return printDedicatedEndpoints(a.Out, models)
}

var inventoryTargets = []string{"codex", "codex-desktop", "claude", "claude-desktop"}

func defaultInventoryRoute(target string) (route, guardian string) {
	if isClaudeTarget(target) {
		return "relay", ""
	}
	return "adapted", defaultGuardianModel
}

func printModelMatrix(ctx context.Context, out io.Writer, models []Model) error {
	// Each column resolves the same authorized project in catalog order.
	columns := make([]modelInventory, 0, len(inventoryTargets))
	for _, target := range inventoryTargets {
		route, guardian := defaultInventoryRoute(target)
		inventory, err := resolveModelInventory(ctx, models, target, route, guardian)
		if err != nil {
			return err
		}
		columns = append(columns, inventory)
	}
	var table strings.Builder
	fmt.Fprintln(&table, "MODEL\t"+strings.Join(inventoryTargets, "\t"))
	for i, model := range models {
		table.WriteString(model.ID)
		for _, inventory := range columns {
			status, _ := inventoryStatus(inventory.choices[i])
			table.WriteByte('\t')
			table.WriteString(status)
		}
		table.WriteByte('\n')
	}
	if len(models) == 0 {
		fmt.Fprintln(&table, "No models available for this project.")
	}
	_, err := io.WriteString(out, table.String())
	return err
}
