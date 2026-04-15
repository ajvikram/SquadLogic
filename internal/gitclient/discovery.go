package gitclient

import (
	"context"
	"encoding/json"
	"fmt"
)

// RepoInfo holds lightweight repository metadata from a single API call.
type RepoInfo struct {
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description"`
	Language      string `json:"language"`
	OpenIssues    int    `json:"open_issues"`
}

// GetRepoInfo fetches basic repository metadata (1 API call).
func (c *Client) GetRepoInfo(ctx context.Context, ownerRepo string) (*RepoInfo, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}

	body, err := c.doGet(ctx, fmt.Sprintf("%s/repos/%s", c.apiURL, repo))
	if err != nil {
		return nil, err
	}

	var raw struct {
		DefaultBranch string `json:"default_branch"`
		Description   string `json:"description"`
		Language      string `json:"language"`
		OpenIssues    int    `json:"open_issues_count"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse repo info: %w", err)
	}

	return &RepoInfo{
		DefaultBranch: raw.DefaultBranch,
		Description:   raw.Description,
		Language:      raw.Language,
		OpenIssues:    raw.OpenIssues,
	}, nil
}

// GetBranches lists branch names for a repository (1 API call, max 30 branches).
func (c *Client) GetBranches(ctx context.Context, ownerRepo string) ([]string, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}

	body, err := c.doGet(ctx, fmt.Sprintf("%s/repos/%s/branches?per_page=30", c.apiURL, repo))
	if err != nil {
		return nil, err
	}

	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse branches: %w", err)
	}

	names := make([]string, len(raw))
	for i, b := range raw {
		names[i] = b.Name
	}
	return names, nil
}
