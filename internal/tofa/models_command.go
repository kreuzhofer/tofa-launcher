package tofa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode"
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
	models, err := a.models(c.ProjectID, key)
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
	return a.listDedicatedEndpoints(ctx, c.ProjectID, key)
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

type dedicatedEndpoint struct {
	Name       string
	ModelName  string `json:"model_name"`
	RoutingKey string `json:"routing_key"`
	Region     string
	Deployment struct{ Status, Readiness string }
}

func (a *App) listDedicatedEndpoints(ctx context.Context, project, key string) error {
	body, err := a.catalogGET(ctx, "/v0/dedicated_endpoints", "dedicated endpoint inventory", project, key)
	if err != nil {
		return err
	}
	var result struct{ Data []dedicatedEndpoint }
	if json.Unmarshal(body, &result) != nil || result.Data == nil {
		return errors.New("invalid dedicated endpoint inventory response")
	}
	if len(result.Data) == 0 {
		_, err := fmt.Fprintln(a.Out, "\nNo dedicated endpoints in this project.")
		return err
	}
	sort.Slice(result.Data, func(i, j int) bool { return result.Data[i].RoutingKey < result.Data[j].RoutingKey })
	var table strings.Builder
	table.WriteString("\nDedicated endpoints (inventory only)\nNAME\tBASE MODEL\tROUTING KEY\tREGION\tSTATUS\tREADINESS\n")
	for _, ep := range result.Data {
		if !validText(ep.RoutingKey, 512) {
			return errors.New("invalid dedicated endpoint routing key")
		}
		fields := []string{ep.Name, ep.ModelName, ep.RoutingKey, ep.Region, ep.Deployment.Status, ep.Deployment.Readiness}
		for i, field := range fields {
			if field == "" {
				fields[i] = "unknown"
				continue
			}
			if strings.IndexFunc(field, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
				return errors.New("invalid text in dedicated endpoint inventory")
			}
		}
		fmt.Fprintln(&table, strings.Join(fields, "\t"))
	}
	_, err = io.WriteString(a.Out, table.String())
	return err
}
