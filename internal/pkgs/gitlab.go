package pkgs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitLabSearchClient queries public Go projects on GitLab.
type GitLabSearchClient struct {
	httpClient *http.Client
	baseURL    string
}

func NewGitLabSearchClient(httpClient *http.Client) *GitLabSearchClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitLabSearchClient{
		httpClient: httpClient,
		baseURL:    "https://gitlab.com/api/v4",
	}
}

type glProjectItem struct {
	ID                int       `json:"id"`
	PathWithNamespace string    `json:"path_with_namespace"`
	WebURL            string    `json:"web_url"`
	Description       string    `json:"description"`
	StarCount         int       `json:"star_count"`
	LastActivityAt    time.Time `json:"last_activity_at"`
}

func (c *GitLabSearchClient) Search(ctx context.Context, query string, limit int) ([]PackageInfo, error) {
	reqURL := fmt.Sprintf("%s/projects?search=%s&scope=projects&order_by=similarity&per_page=%d",
		c.baseURL, url.QueryEscape(query), limit)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Go-Clef-Agent/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gitlab search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gitlab api returned status %d", resp.StatusCode)
	}

	var items []glProjectItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, fmt.Errorf("failed to decode gitlab response: %w", err)
	}

	var pkgs []PackageInfo
	for _, item := range items {
		lastAct := item.LastActivityAt
		importPath := "gitlab.com/" + strings.TrimPrefix(item.PathWithNamespace, "https://gitlab.com/")

		pkgs = append(pkgs, PackageInfo{
			Name:        item.PathWithNamespace,
			ImportPath:  importPath,
			Source:      SourceGitLab,
			Description: item.Description,
			Stars:       item.StarCount,
			License:     "OpenSource",
			RepoURL:     item.WebURL,
			LastUpdated: &lastAct,
		})
	}

	return pkgs, nil
}

