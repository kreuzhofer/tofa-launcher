package tofa

import (
	"errors"
	"fmt"
)

func (a *App) listModels(s Store, args []string) error {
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
	route := "adapted"
	switch *target {
	case "codex", "codex-desktop", "":
	case "claude", "claude-desktop":
		route = "relay"
	default:
		return fmt.Errorf("unknown inventory target %q", *target)
	}
	if *direct {
		if *target != "codex" {
			return errors.New("--direct requires --target codex")
		}
		route = "direct"
	}
	if guardian != "" && (route != "adapted" || *target == "") {
		return errors.New("--guardian-model requires an adapted Codex target")
	}
	if route == "adapted" && guardian == "" {
		guardian = defaultGuardianModel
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
		inventory, err := resolveModelInventory(models, *target, route, guardian)
		if err != nil {
			return err
		}
		printTargetInventory(a.Out, inventory)
		return nil
	}
	fmt.Fprintln(a.Out, "MODEL\tCODEX COMPATIBILITY")
	for _, m := range models {
		fmt.Fprintln(a.Out, m.ID+"\tunverified")
	}
	if len(models) == 0 {
		fmt.Fprintln(a.Out, "No models available for this project.")
	}
	return nil
}
