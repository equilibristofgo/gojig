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

// GitHubSearchClient queries public Go repositories on GitHub.
type GitHubSearchClient struct {
	httpClient *http.Client
	baseURL    string
}

func NewGitHubSearchClient(httpClient *http.Client) *GitHubSearchClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitHubSearchClient{
		httpClient: httpClient,
		baseURL:    "https://api.github.com",
	}
}

type ghSearchResponse struct {
	TotalCount int `json:"total_count"`
	Items      []struct {
		FullName        string    `json:"full_name"`
		HTMLURL         string    `json:"html_url"`
		Description     string    `json:"description"`
		StargazersCount int       `json:"stargazers_count"`
		PushedAt        time.Time `json:"pushed_at"`
		Archived        bool      `json:"archived"`
		License         *struct {
			SpdxID string `json:"spdx_id"`
			Name   string `json:"name"`
		} `json:"license"`
	} `json:"items"`
}

func (c *GitHubSearchClient) Search(ctx context.Context, query string, limit int) ([]PackageInfo, error) {
	// Construct targeted search query: language:go not archived
	q := fmt.Sprintf("%s language:go archived:false", query)
	reqURL := fmt.Sprintf("%s/search/repositories?q=%s&sort=stars&order=desc&per_page=%d",
		c.baseURL, url.QueryEscape(q), limit)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Go-Clef-Agent/1.0")
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api returned status %d", resp.StatusCode)
	}

	var data ghSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("failed to decode github search response: %w", err)
	}

	var pkgs []PackageInfo
	for _, item := range data.Items {
		lic := "Unknown"
		if item.License != nil && item.License.SpdxID != "" {
			lic = item.License.SpdxID
		}

		pushed := item.PushedAt
		importPath := "github.com/" + strings.TrimPrefix(item.FullName, "https://github.com/")

		pkgs = append(pkgs, PackageInfo{
			Name:        item.FullName,
			ImportPath:  importPath,
			Source:      SourceGitHub,
			Description: item.Description,
			Stars:       item.StargazersCount,
			License:     lic,
			RepoURL:     item.HTMLURL,
			LastUpdated: &pushed,
		})
	}

	return pkgs, nil
}

