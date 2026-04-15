package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// ProjectInfo holds lightweight project metadata.
type ProjectInfo struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	IssueTypes []string `json:"issue_types"`
}

// GetProjects fetches all accessible Jira projects.
// Races two strategies in parallel: /project/search (Cloud) and /project (Server).
// Returns the first successful result.
func (c *Client) GetProjects(ctx context.Context) ([]ProjectInfo, error) {
	type result struct {
		projects []ProjectInfo
		err      error
		source   string
	}
	ch := make(chan result, 2)

	// Strategy 1: paginated search endpoint (Jira Cloud preferred)
	go func() {
		p, err := c.getProjectsViaSearch(ctx)
		ch <- result{p, err, "search"}
	}()

	// Strategy 2: simple list endpoint (works on Jira Server and some Cloud instances)
	go func() {
		p, err := c.getProjectsViaList(ctx)
		ch <- result{p, err, "list"}
	}()

	var searchErr, listErr error
	for i := 0; i < 2; i++ {
		r := <-ch
		if len(r.projects) > 0 {
			fmt.Fprintf(os.Stderr, "[GetProjects] /project/%s returned %d project(s)\n", r.source, len(r.projects))
			return r.projects, nil
		}
		if r.err != nil {
			fmt.Fprintf(os.Stderr, "[GetProjects] /project/%s failed: %v\n", r.source, r.err)
			if r.source == "search" {
				searchErr = r.err
			} else {
				listErr = r.err
			}
		}
	}

	if searchErr != nil && listErr != nil {
		return nil, fmt.Errorf("project/search: %v; project list: %v", searchErr, listErr)
	}
	if searchErr != nil {
		return nil, fmt.Errorf("project/search: %v", searchErr)
	}
	if listErr != nil {
		return nil, fmt.Errorf("project list: %v", listErr)
	}
	return nil, fmt.Errorf("both endpoints returned 0 projects — check permissions")
}

// GetProject fetches a single project by key.
func (c *Client) GetProject(ctx context.Context, key string) (*ProjectInfo, error) {
	url := fmt.Sprintf("%s/project/%s", c.apiPath(), key)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Key        string `json:"key"`
		Name       string `json:"name"`
		IssueTypes []struct {
			Name string `json:"name"`
		} `json:"issueTypes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse project %s: %w", key, err)
	}
	types := make([]string, len(raw.IssueTypes))
	for j, t := range raw.IssueTypes {
		types[j] = t.Name
	}
	return &ProjectInfo{Key: raw.Key, Name: raw.Name, IssueTypes: types}, nil
}

func (c *Client) getProjectsViaSearch(ctx context.Context) ([]ProjectInfo, error) {
	var allProjects []ProjectInfo
	startAt := 0
	for {
		url := fmt.Sprintf("%s/project/search?startAt=%d&maxResults=50&expand=issueTypes", c.apiPath(), startAt)
		body, err := c.doGet(ctx, url)
		if err != nil {
			return nil, err
		}
		if startAt == 0 {
			fmt.Fprintf(os.Stderr, "[GetProjects] /project/search raw (%d bytes): %.500s\n", len(body), string(body))
		}

		var page struct {
			Values []struct {
				Key        string `json:"key"`
				Name       string `json:"name"`
				IssueTypes []struct {
					Name string `json:"name"`
				} `json:"issueTypes"`
			} `json:"values"`
			Total int `json:"total"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("parse projects: %w", err)
		}
		for _, p := range page.Values {
			types := make([]string, len(p.IssueTypes))
			for j, t := range p.IssueTypes {
				types[j] = t.Name
			}
			allProjects = append(allProjects, ProjectInfo{Key: p.Key, Name: p.Name, IssueTypes: types})
		}
		startAt += len(page.Values)
		if startAt >= page.Total || len(page.Values) == 0 {
			break
		}
	}
	return allProjects, nil
}

func (c *Client) getProjectsViaList(ctx context.Context) ([]ProjectInfo, error) {
	url := fmt.Sprintf("%s/project?expand=issueTypes", c.apiPath())
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "[GetProjects] /project raw (%d bytes): %.500s\n", len(body), string(body))

	var raw []struct {
		Key        string `json:"key"`
		Name       string `json:"name"`
		IssueTypes []struct {
			Name string `json:"name"`
		} `json:"issueTypes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse projects list: %w", err)
	}
	projects := make([]ProjectInfo, len(raw))
	for i, p := range raw {
		types := make([]string, len(p.IssueTypes))
		for j, t := range p.IssueTypes {
			types[j] = t.Name
		}
		projects[i] = ProjectInfo{Key: p.Key, Name: p.Name, IssueTypes: types}
	}
	return projects, nil
}

// GetStatuses fetches all statuses available in the Jira instance (1 API call).
func (c *Client) GetStatuses(ctx context.Context) ([]string, error) {
	body, err := c.doGet(ctx, fmt.Sprintf("%s/status", c.apiPath()))
	if err != nil {
		return nil, err
	}

	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse statuses: %w", err)
	}

	seen := make(map[string]bool)
	var statuses []string
	for _, s := range raw {
		if !seen[s.Name] {
			seen[s.Name] = true
			statuses = append(statuses, s.Name)
		}
	}
	return statuses, nil
}

// GetOpenIssueCount returns the count of open issues for a project (minimal payload).
func (c *Client) GetOpenIssueCount(ctx context.Context, projectKey string) (int, error) {
	jql := fmt.Sprintf("project = %s AND resolution = Unresolved", projectKey)
	return c.CountIssues(ctx, jql)
}
