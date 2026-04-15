// Package jira provides a Jira REST API client for SquadLogic agents.
// Adapted from the MCP server reference at apm0046639-eososs-dn-mcp-servers.
package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/security"
)

// Client interacts with the Jira REST API (v3/v2 compatible).
type Client struct {
	baseURL    string // e.g. https://company.atlassian.net or https://jira.company.com/jira
	email      string // email (cloud) or username (server)
	apiToken   string // API token (cloud), password, or PAT (server)
	projectKey string
	httpClient *http.Client
	isServer   bool   // true for Jira Server / Data Center
	authMethod string // "basic" or "pat"

	// JQL search result cache (3-min TTL)
	cacheMu sync.RWMutex
	cache   map[string]*searchCacheEntry
}

// searchCacheEntry holds a cached JQL search result.
type searchCacheEntry struct {
	result *SearchResult
	at     time.Time
}

const searchCacheTTL = 3 * time.Minute

// Issue represents a Jira issue.
type Issue struct {
	Key         string `json:"key"`
	Summary     string `json:"summary"`
	Status      string `json:"status"`
	Type        string `json:"type"`
	Priority    string `json:"priority"`
	Assignee    string `json:"assignee"`
	Description string `json:"description"`
	Created     string `json:"created"`
	Updated     string `json:"updated"`
	Labels      []string `json:"labels,omitempty"`
}

// SearchResult holds JQL search results.
type SearchResult struct {
	Total  int     `json:"total"`
	Issues []Issue `json:"issues"`
}

// NewClient creates a Jira client from config values.
// cfg.Type can be "cloud" (default) or "server" for Jira Server/Data Center.
// cfg.AuthMethod can be "basic" (default) or "pat" for Personal Access Token (Bearer).
func NewClient(cfg config.JiraConfig, apiToken string) *Client {
	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	jiraType := strings.ToLower(cfg.Type)
	isServer := jiraType == "server" || jiraType == "datacenter"

	authMethod := strings.ToLower(cfg.AuthMethod)
	if authMethod == "" {
		authMethod = "basic"
	}

	return &Client{
		baseURL:    strings.TrimRight(cfg.URL, "/"),
		email:      cfg.Username,
		apiToken:   apiToken,
		projectKey: cfg.ProjectKey,
		httpClient: httpClient,
		isServer:   isServer,
		authMethod: authMethod,
		cache:      make(map[string]*searchCacheEntry),
	}
}

// apiPath returns the versioned REST API base path.
// Cloud uses /rest/api/3, Server/Data Center uses /rest/api/2.
func (c *Client) apiPath() string {
	if c.isServer {
		return c.baseURL + "/rest/api/2"
	}
	return c.baseURL + "/rest/api/3"
}

// Available returns true if the client is properly configured.
func (c *Client) Available() bool {
	return c.baseURL != "" && c.email != "" && c.apiToken != ""
}

// GetIssue fetches a single Jira issue by key.
func (c *Client) GetIssue(ctx context.Context, issueKey string) (*Issue, error) {
	url := fmt.Sprintf("%s/issue/%s", c.apiPath(), issueKey)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Key    string `json:"key"`
		Fields struct {
			Summary     string `json:"summary"`
			Description interface{} `json:"description"` // can be ADF or string
			Status      struct{ Name string } `json:"status"`
			IssueType   struct{ Name string } `json:"issuetype"`
			Priority    *struct{ Name string } `json:"priority"`
			Assignee    *struct{ DisplayName string } `json:"assignee"`
			Created     string `json:"created"`
			Updated     string `json:"updated"`
			Labels      []string `json:"labels"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse issue: %w", err)
	}

	desc := ""
	switch v := raw.Fields.Description.(type) {
	case string:
		desc = v
	default:
		// ADF — serialize back to readable JSON
		if v != nil {
			b, _ := json.MarshalIndent(v, "", "  ")
			desc = string(b)
		}
	}

	issue := &Issue{
		Key:         raw.Key,
		Summary:     raw.Fields.Summary,
		Status:      raw.Fields.Status.Name,
		Type:        raw.Fields.IssueType.Name,
		Description: desc,
		Created:     raw.Fields.Created,
		Updated:     raw.Fields.Updated,
		Labels:      raw.Fields.Labels,
	}
	if raw.Fields.Priority != nil {
		issue.Priority = raw.Fields.Priority.Name
	}
	if raw.Fields.Assignee != nil {
		issue.Assignee = raw.Fields.Assignee.DisplayName
	} else {
		issue.Assignee = "Unassigned"
	}

	return issue, nil
}

// CountIssues returns the total count of issues matching a JQL query without fetching issue data.
// Cloud: tries /rest/api/2/search (reliable total), falls back to paginated /search/jql counting.
// Server: uses /rest/api/2/search directly.
func (c *Client) CountIssues(ctx context.Context, jql string) (int, error) {
	// API v2 /search with maxResults=0 returns real total across all pages
	v2URL := c.baseURL + "/rest/api/2/search"
	payload := map[string]interface{}{
		"jql":        jql,
		"maxResults": 0,
		"fields":     []string{"key"},
	}

	body, err := c.doPost(ctx, v2URL, payload)
	if err != nil {
		// Try GET variant
		body, err = c.doGet(ctx, fmt.Sprintf("%s?jql=%s&maxResults=0", v2URL, queryEscape(jql)))
	}
	if err == nil {
		var raw struct {
			Total int `json:"total"`
		}
		if json.Unmarshal(body, &raw) == nil {
			return raw.Total, nil // total=0 is valid (no matching issues)
		}
	}

	// v2 unavailable (410) — use v3 /search/jql with pagination to count
	if !c.isServer {
		count := 0
		nextPageToken := ""
		for i := 0; i < 20; i++ { // safety limit: 20 pages × 100 = 2000 max
			reqPayload := map[string]interface{}{
				"jql":        jql,
				"maxResults": 100,
				"fields":     []string{"key"},
			}
			if nextPageToken != "" {
				reqPayload["nextPageToken"] = nextPageToken
			}
			body, err := c.doPost(ctx, fmt.Sprintf("%s/search/jql", c.apiPath()), reqPayload)
			if err != nil {
				if count > 0 {
					return count, nil
				}
				return 0, err
			}
			var raw struct {
				Issues        []interface{} `json:"issues"`
				NextPageToken string        `json:"nextPageToken"`
			}
			if json.Unmarshal(body, &raw) != nil {
				break
			}
			count += len(raw.Issues)
			if raw.NextPageToken == "" || len(raw.Issues) == 0 {
				break
			}
			nextPageToken = raw.NextPageToken
		}
		return count, nil
	}

	return 0, fmt.Errorf("count issues failed for JQL: %s", jql)
}

// SearchIssues performs a JQL search.
// Cloud: tries the newer /search/jql endpoint first, falls back to /search.
// Server: uses /search directly (v2 API).
func (c *Client) SearchIssues(ctx context.Context, jql string, limit int) (*SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}

	// Check cache
	cacheKey := fmt.Sprintf("%s|%d", jql, limit)
	c.cacheMu.RLock()
	if entry, ok := c.cache[cacheKey]; ok && time.Since(entry.at) < searchCacheTTL {
		c.cacheMu.RUnlock()
		return entry.result, nil
	}
	c.cacheMu.RUnlock()

	searchFields := []string{"summary", "status", "issuetype", "priority", "assignee", "created", "updated", "labels"}
	var body []byte
	var err error

	if c.isServer {
		// Jira Server/Data Center: POST /rest/api/2/search
		payload := map[string]interface{}{
			"jql":        jql,
			"maxResults": limit,
			"fields":     searchFields,
		}
		body, err = c.doPost(ctx, fmt.Sprintf("%s/search", c.apiPath()), payload)
		if err != nil {
			// Fallback: GET with query params
			body, err = c.doGet(ctx, fmt.Sprintf("%s/search?jql=%s&maxResults=%d",
				c.apiPath(), queryEscape(jql), limit))
			if err != nil {
				return nil, err
			}
		}
	} else {
		// Jira Cloud: try new /search/jql endpoint first (Atlassian migrated search in 2025)
		newPayload := map[string]interface{}{
			"jql":        jql,
			"maxResults": limit,
			"fields":     searchFields,
		}
		body, err = c.doPost(ctx, fmt.Sprintf("%s/search/jql", c.apiPath()), newPayload)
		if err != nil {
			// Fallback to legacy endpoint
			body, err = c.doPost(ctx, fmt.Sprintf("%s/search", c.apiPath()), newPayload)
			if err != nil {
				// Last resort: try GET with query params
				body, err = c.doGet(ctx, fmt.Sprintf("%s/search/jql?jql=%s&maxResults=%d",
					c.apiPath(), queryEscape(jql), limit))
				if err != nil {
					return nil, err
				}
			}
		}
	}

	var raw struct {
		Total  int `json:"total"`
		Issues []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary   string `json:"summary"`
				Status    struct{ Name string } `json:"status"`
				IssueType struct{ Name string } `json:"issuetype"`
				Priority  *struct{ Name string } `json:"priority"`
				Assignee  *struct{ DisplayName string } `json:"assignee"`
				Created   string `json:"created"`
				Updated   string `json:"updated"`
				Labels    []string `json:"labels"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse search: %w", err)
	}

	result := &SearchResult{Total: raw.Total}
	for _, ri := range raw.Issues {
		issue := Issue{
			Key:     ri.Key,
			Summary: ri.Fields.Summary,
			Status:  ri.Fields.Status.Name,
			Type:    ri.Fields.IssueType.Name,
			Created: ri.Fields.Created,
			Updated: ri.Fields.Updated,
			Labels:  ri.Fields.Labels,
		}
		if ri.Fields.Priority != nil {
			issue.Priority = ri.Fields.Priority.Name
		}
		if ri.Fields.Assignee != nil {
			issue.Assignee = ri.Fields.Assignee.DisplayName
		} else {
			issue.Assignee = "Unassigned"
		}
		result.Issues = append(result.Issues, issue)
	}

	// Store in cache
	c.cacheMu.Lock()
	c.cache[cacheKey] = &searchCacheEntry{result: result, at: time.Now()}
	c.cacheMu.Unlock()

	return result, nil
}

// SearchAllIssues fetches all issues matching a JQL query by paginating through results.
// Cloud: uses nextPageToken pagination via /search/jql.
// Server: uses startAt offset pagination via /search.
// maxPages limits the number of API calls (default 10 → up to 1000 issues).
func (c *Client) SearchAllIssues(ctx context.Context, jql string, maxPages int) (*SearchResult, error) {
	if maxPages <= 0 {
		maxPages = 10
	}
	searchFields := []string{"summary", "status", "issuetype", "priority", "assignee", "created", "updated", "labels"}
	result := &SearchResult{}

	if c.isServer {
		// Server: offset-based pagination
		for page := 0; page < maxPages; page++ {
			sr, err := c.SearchIssues(ctx, jql, 100)
			if err != nil {
				if len(result.Issues) > 0 {
					return result, nil
				}
				return nil, err
			}
			result.Issues = append(result.Issues, sr.Issues...)
			result.Total = sr.Total
			if len(sr.Issues) < 100 {
				break
			}
		}
		return result, nil
	}

	// Cloud: token-based pagination via /search/jql
	nextPageToken := ""
	for page := 0; page < maxPages; page++ {
		payload := map[string]interface{}{
			"jql":        jql,
			"maxResults": 100,
			"fields":     searchFields,
		}
		if nextPageToken != "" {
			payload["nextPageToken"] = nextPageToken
		}
		body, err := c.doPost(ctx, fmt.Sprintf("%s/search/jql", c.apiPath()), payload)
		if err != nil {
			if len(result.Issues) > 0 {
				return result, nil
			}
			return nil, err
		}
		var raw struct {
			Issues []struct {
				Key    string `json:"key"`
				Fields struct {
					Summary   string                         `json:"summary"`
					Status    struct{ Name string }            `json:"status"`
					IssueType struct{ Name string }            `json:"issuetype"`
					Priority  *struct{ Name string }           `json:"priority"`
					Assignee  *struct{ DisplayName string }    `json:"assignee"`
					Created   string                           `json:"created"`
					Updated   string                           `json:"updated"`
					Labels    []string                         `json:"labels"`
				} `json:"fields"`
			} `json:"issues"`
			NextPageToken string `json:"nextPageToken"`
		}
		if json.Unmarshal(body, &raw) != nil {
			break
		}
		for _, ri := range raw.Issues {
			issue := Issue{
				Key:     ri.Key,
				Summary: ri.Fields.Summary,
				Status:  ri.Fields.Status.Name,
				Type:    ri.Fields.IssueType.Name,
				Created: ri.Fields.Created,
				Updated: ri.Fields.Updated,
				Labels:  ri.Fields.Labels,
			}
			if ri.Fields.Priority != nil {
				issue.Priority = ri.Fields.Priority.Name
			}
			if ri.Fields.Assignee != nil {
				issue.Assignee = ri.Fields.Assignee.DisplayName
			} else {
				issue.Assignee = "Unassigned"
			}
			result.Issues = append(result.Issues, issue)
		}
		if raw.NextPageToken == "" || len(raw.Issues) == 0 {
			break
		}
		nextPageToken = raw.NextPageToken
	}
	result.Total = len(result.Issues)
	return result, nil
}

// CreateIssue creates a new Jira issue. Returns the issue key.
func (c *Client) CreateIssue(ctx context.Context, projectKey, issueType, summary, description string, labels []string) (string, error) {
	if projectKey == "" {
		projectKey = c.projectKey
	}
	if projectKey == "" {
		return "", fmt.Errorf("project_key required")
	}
	if issueType == "" {
		issueType = "Task"
	}

	fields := map[string]interface{}{
		"project":   map[string]string{"key": projectKey},
		"issuetype": map[string]string{"name": issueType},
		"summary":   summary,
	}
	if description != "" {
		if c.isServer {
			// Jira Server/Data Center (API v2): plain text string
			fields["description"] = description
		} else {
			// Jira Cloud (API v3): Atlassian Document Format
			fields["description"] = map[string]interface{}{
				"type":    "doc",
				"version": 1,
				"content": []interface{}{
					map[string]interface{}{
						"type": "paragraph",
						"content": []interface{}{
							map[string]interface{}{"type": "text", "text": description},
						},
					},
				},
			}
		}
	}
	if len(labels) > 0 {
		fields["labels"] = labels
	}

	payload := map[string]interface{}{"fields": fields}
	body, err := c.doPost(ctx, fmt.Sprintf("%s/issue", c.apiPath()), payload)
	if err != nil {
		return "", err
	}

	var result struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse create response: %w", err)
	}
	return result.Key, nil
}

// AddComment adds a comment to an issue.
func (c *Client) AddComment(ctx context.Context, issueKey, comment string) error {
	var payload map[string]interface{}
	if c.isServer {
		// Jira Server/Data Center (API v2): plain text string
		payload = map[string]interface{}{"body": comment}
	} else {
		// Jira Cloud (API v3): Atlassian Document Format
		payload = map[string]interface{}{
			"body": map[string]interface{}{
				"type":    "doc",
				"version": 1,
				"content": []interface{}{
					map[string]interface{}{
						"type": "paragraph",
						"content": []interface{}{
							map[string]interface{}{"type": "text", "text": comment},
						},
					},
				},
			},
		}
	}
	_, err := c.doPost(ctx, fmt.Sprintf("%s/issue/%s/comment", c.apiPath(), issueKey), payload)
	return err
}

// --- HTTP helpers ---

func (c *Client) doGet(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	return c.doRequest(req)
}

func (c *Client) doPost(ctx context.Context, url string, payload interface{}) ([]byte, error) {
	jsonBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req)
}

func (c *Client) doRequest(req *http.Request) ([]byte, error) {
	if c.authMethod == "pat" {
		req.Header.Set("Authorization", "Bearer "+c.apiToken)
	} else {
		req.SetBasicAuth(c.email, c.apiToken)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "SquadLogic/1.0")
	if c.isServer {
		req.Header.Set("X-Atlassian-Token", "no-check")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jira request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jira API error (%d): %s", resp.StatusCode, string(body))
	}
	return body, nil
}

func queryEscape(s string) string {
	return url.QueryEscape(s)
}

// SprintInfo represents a Jira sprint.
type SprintInfo struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // "active", "closed", "future"
}

// agilePath returns the Jira Agile REST API base path.
func (c *Client) agilePath() string {
	return c.baseURL + "/rest/agile/1.0"
}

// GetBoardIDForProject finds the Scrum/Kanban board ID for a project key.
func (c *Client) GetBoardIDForProject(ctx context.Context, projectKey string) (int, error) {
	url := fmt.Sprintf("%s/board?projectKeyOrId=%s&maxResults=1", c.agilePath(), queryEscape(projectKey))
	body, err := c.doGet(ctx, url)
	if err != nil {
		return 0, err
	}
	var resp struct {
		Values []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"values"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("parse boards: %w", err)
	}
	if len(resp.Values) == 0 {
		return 0, fmt.Errorf("no board found for project %s", projectKey)
	}
	return resp.Values[0].ID, nil
}

// GetSprints returns sprints for a board, optionally filtered by state ("active","closed","future").
// Pass empty state for all sprints.
func (c *Client) GetSprints(ctx context.Context, boardID int, state string) ([]SprintInfo, error) {
	url := fmt.Sprintf("%s/board/%d/sprint?maxResults=50", c.agilePath(), boardID)
	if state != "" {
		url += "&state=" + queryEscape(state)
	}
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Values []struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"values"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse sprints: %w", err)
	}
	sprints := make([]SprintInfo, len(resp.Values))
	for i, v := range resp.Values {
		sprints[i] = SprintInfo{ID: v.ID, Name: v.Name, State: v.State}
	}
	return sprints, nil
}

// GetSprintIssues returns issues in a specific sprint.
func (c *Client) GetSprintIssues(ctx context.Context, sprintID, limit int) (*SearchResult, error) {
	url := fmt.Sprintf("%s/sprint/%d/issue?maxResults=%d", c.agilePath(), sprintID, limit)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}
	return c.parseSearchResult(body)
}

// parseSearchResult extracts issues from a Jira search/agile response.
func (c *Client) parseSearchResult(body []byte) (*SearchResult, error) {
	var raw struct {
		Total  int `json:"total"`
		Issues []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary  string `json:"summary"`
				Status   struct{ Name string } `json:"status"`
				Priority *struct{ Name string } `json:"priority"`
				Assignee *struct {
					DisplayName string `json:"displayName"`
					Name        string `json:"name"`
				} `json:"assignee"`
				IssueType struct{ Name string } `json:"issuetype"`
				Created   string `json:"created"`
				Updated   string `json:"updated"`
				Labels    []string `json:"labels"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse issues: %w", err)
	}
	issues := make([]Issue, len(raw.Issues))
	for i, ri := range raw.Issues {
		assignee := ""
		if ri.Fields.Assignee != nil {
			assignee = ri.Fields.Assignee.DisplayName
			if assignee == "" {
				assignee = ri.Fields.Assignee.Name
			}
		}
		priority := ""
		if ri.Fields.Priority != nil {
			priority = ri.Fields.Priority.Name
		}
		issues[i] = Issue{
			Key:      ri.Key,
			Summary:  ri.Fields.Summary,
			Status:   ri.Fields.Status.Name,
			Type:     ri.Fields.IssueType.Name,
			Priority: priority,
			Assignee: assignee,
			Created:  ri.Fields.Created,
			Updated:  ri.Fields.Updated,
			Labels:   ri.Fields.Labels,
		}
	}
	return &SearchResult{Total: raw.Total, Issues: issues}, nil
}
