package tofa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const Endpoint = "https://api.tokenfactory.nebius.com/v1"

type Model struct {
	Dedicated     *dedicatedEndpoint `json:"-"`
	ID            string             `json:"id"`
	ContextLength int                `json:"context_length,omitempty"`
	Architecture  *struct {
		Modality string `json:"modality"`
	} `json:"architecture,omitempty"`
	SupportedFeatures []string `json:"supported_features"`
}

// Scoped to a single invocation that fetched its project during first-use login.
type projectCatalog struct {
	project, key string
	models       []Model
}

func (a *App) models(project, key string) ([]Model, error) {
	return a.projectModels(project, key, false)
}
func (a *App) projectModels(project, key string, strictDiscovery bool) ([]Model, error) {
	if snapshot := a.onboardingCatalog; snapshot != nil && snapshot.project == project && snapshot.key == key {
		a.onboardingCatalog = nil
		return snapshot.models, nil
	}
	body, err := a.catalogGET(context.Background(), "models", "model catalog", project, key)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []Model `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || result.Data == nil {
		return nil, errors.New("invalid model catalog response")
	}
	unique := map[string]bool{}
	models := []Model{}
	for _, m := range result.Data {
		if !validText(m.ID, 512) {
			return nil, errors.New("catalog contains an invalid model ID")
		}
		if !unique[m.ID] {
			models = append(models, m)
			unique[m.ID] = true
		}
	}
	if a.DiscoverDedicated {
		deployments, err := a.dedicatedModels(project, key, unique)
		if err != nil {
			if strictDiscovery || len(models) == 0 {
				return nil, err
			}
			fmt.Fprintf(a.Out, "Dedicated endpoints unavailable: %v. Showing the public model catalog.\n", err)
		}
		models = append(models, deployments...)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

func (a *App) catalogGET(ctx context.Context, path, label, project, key string) ([]byte, error) {
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = Endpoint
	}
	u, err := url.Parse(strings.TrimRight(endpoint, "/") + "/")
	if err != nil {
		return nil, errors.New("invalid endpoint")
	}
	u = u.ResolveReference(&url.URL{Path: path})
	q := u.Query()
	if project != "" {
		q.Set("ai_project_id", project)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	// Never carry a saved key across a redirect, even on the same host.
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := copyClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s connection failed; check network and endpoint availability", label)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d; check API key, project ID and service availability", label, res.StatusCode)
	}
	const max = 4 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(body) > max {
		return nil, fmt.Errorf("%s unreadable or too large", label)
	}
	return body, nil
}
