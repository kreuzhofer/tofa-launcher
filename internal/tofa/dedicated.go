package tofa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

type dedicatedHostKey struct{}
type dedicatedEndpoint struct {
	Name          string
	ModelName     string `json:"model_name"`
	Flavor        string `json:"flavor_name"`
	CustomWeights string `json:"custom_weights_id"`
	RoutingKey    string `json:"routing_key"`
	Region        string
	Enabled       bool
	Deployment    struct{ Status, Readiness string }
	templateBase  string
	contextLimit  int
	useCases      []string
}
type dedicatedTemplate struct {
	Name     string
	Metadata struct {
		Window int    `json:"context_window_k"`
		HF     string `json:"huggingface_url"`
	}
	Flavors map[string]struct {
		UseCases []string `json:"use_cases"`
	}
}

var regionID = regexp.MustCompile(`^[a-z]{2}-[a-z]+[0-9]{1,2}$`)

func (ep dedicatedEndpoint) baseURL() string {
	if ep.Region == "eu-north1" {
		return Endpoint
	}
	if !regionID.MatchString(ep.Region) {
		return ""
	}
	return "https://api.tokenfactory." + ep.Region + ".nebius.com/v1"
}
func (inventory modelInventory) modelEndpoint(model, public string) string {
	if ep := inventory.dedicated[model]; ep != nil {
		return ep.baseURL()
	}
	return public
}
func (ep dedicatedEndpoint) displayName() string {
	return ep.Name + " (Dedicated · " + ep.Region + ")"
}
func (ep dedicatedEndpoint) unavailable() string {
	if !ep.Enabled || (ep.Deployment.Readiness != "ready" && ep.Deployment.Readiness != "partially_ready") {
		return "Dedicated endpoint: " + ep.Deployment.Status + " / " + ep.Deployment.Readiness
	}
	if ep.baseURL() == "" {
		return "Unknown dedicated endpoint region"
	}
	if ep.CustomWeights != "" || ep.templateBase == "" || ep.contextLimit == 0 {
		return "Awaiting dedicated model template metadata"
	}
	return ""
}
func (ep dedicatedEndpoint) metadata(registry modelRegistry) modelMetadata {
	candidate, known := registry.Models[ep.templateBase]
	if !known {
		return modelMetadata{}
	}
	candidate.DisplayName = ep.displayName()
	candidate.Context = min(ep.contextLimit, candidate.Context)
	candidate.Responses = candidate.Responses && slices.Contains(ep.useCases, "responses_api")
	candidate.Tools = candidate.Tools && slices.Contains(ep.useCases, "function_calling")
	candidate.CodexGuardian = false
	candidate.CodexNaming = false
	candidate.Modalities = slices.DeleteFunc(slices.Clone(candidate.Modalities), func(modality string) bool { return !slices.Contains(ep.useCases, modality) })
	return candidate
}
func (a *App) dedicatedModels(project, key string, seen map[string]bool) ([]Model, error) {
	var endpoints []dedicatedEndpoint
	if err := a.dedicatedList(project, key, "", &endpoints); err != nil {
		return nil, err
	}
	if len(endpoints) == 0 {
		return nil, nil
	}
	templates := map[string]dedicatedTemplate{}
	if slices.ContainsFunc(endpoints, func(ep dedicatedEndpoint) bool { return ep.Enabled }) {
		var rows []dedicatedTemplate
		if err := a.dedicatedList(project, key, "/templates", &rows); err != nil {
			return nil, err
		}
		for _, t := range rows {
			if _, exists := templates[t.Name]; exists {
				return nil, errors.New("duplicate dedicated model template")
			}
			templates[t.Name] = t
		}
	}
	var models []Model
	for i := range endpoints {
		ep := &endpoints[i]
		if !strings.HasPrefix(ep.RoutingKey, "dedicated/") || !validText(ep.RoutingKey, 512) || seen[ep.RoutingKey] {
			return nil, errors.New("invalid or duplicate dedicated endpoint routing key")
		}
		for _, v := range []string{ep.Name, ep.ModelName, ep.Region, ep.Deployment.Status, ep.Deployment.Readiness} {
			if strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
				return nil, errors.New("invalid text in dedicated endpoint inventory")
			}
		}
		t := templates[ep.ModelName]
		if flavor, ok := t.Flavors[ep.Flavor]; ok && t.Metadata.Window > 0 && t.Metadata.Window <= 100000 {
			ep.templateBase = ep.ModelName
			if repo, ok := strings.CutPrefix(t.Metadata.HF, "https://huggingface.co/"); ok {
				ep.templateBase = repo
			}
			ep.contextLimit = t.Metadata.Window * 1000
			ep.useCases = flavor.UseCases
		}
		seen[ep.RoutingKey] = true
		models = append(models, Model{ID: ep.RoutingKey, Dedicated: ep})
	}
	return models, nil
}
func (a *App) dedicatedList(project, key, suffix string, rows any) error {
	body, err := a.catalogGET(context.Background(), "/v0/dedicated_endpoints"+suffix, "dedicated endpoint inventory", project, key)
	if err != nil {
		return err
	}
	var result struct{ Data json.RawMessage }
	if json.Unmarshal(body, &result) != nil || len(result.Data) == 0 || result.Data[0] != '[' || json.Unmarshal(result.Data, rows) != nil {
		return errors.New("invalid dedicated endpoint inventory response")
	}
	return nil
}
func printDedicatedEndpoints(out io.Writer, models []Model) error {
	var table strings.Builder
	for _, m := range models {
		if ep := m.Dedicated; ep != nil {
			if table.Len() == 0 {
				table.WriteString("\nDedicated endpoints\nNAME\tBASE MODEL\tROUTING KEY\tREGION\tSTATUS\tREADINESS\n")
			}
			fmt.Fprintf(&table, "%s\t%s\t%s\t%s\t%s\t%s\n", ep.Name, ep.ModelName, ep.RoutingKey, ep.Region, ep.Deployment.Status, ep.Deployment.Readiness)
		}
	}
	if table.Len() == 0 {
		table.WriteString("\nNo dedicated endpoints in this project.\n")
	}
	_, err := io.WriteString(out, table.String())
	return err
}
