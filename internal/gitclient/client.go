// Package gitclient provides a GitHub REST API client for code operations.
// Adapted from the MCP server reference at apm0046639-eososs-dn-mcp-servers.
// This is separate from internal/github which handles Copilot OAuth auth.
package gitclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/security"
)

// Client interacts with the GitHub REST API for code operations.
type Client struct {
	apiURL      string // https://api.github.com
	pat         string
	defaultRepo string // "owner/repo"
	httpClient  *http.Client
}

// FileContent represents a file from a GitHub repo.
type FileContent struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Content string `json:"content"`
	SHA     string `json:"sha"`
	Size    int    `json:"size"`
}

// Commit represents a GitHub commit.
type Commit struct {
	SHA     string `json:"sha"`
	Message string `json:"message"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	URL     string `json:"url"`
}

// PullRequest represents a GitHub PR.
type PullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
	Author string `json:"author"`
	Base   string `json:"base"`
	Head   string `json:"head"`
	URL    string `json:"url"`
}

// Issue represents a GitHub issue.
type Issue struct {
	Number int      `json:"number"`
	Title  string   `json:"title"`
	State  string   `json:"state"`
	Author string   `json:"author"`
	URL    string   `json:"url"`
	Labels []string `json:"labels"`
}

// NewClient creates a GitHub code client from config values.
func NewClient(cfg config.GitHubConfig, pat string) *Client {
	apiURL := cfg.APIURL
	if apiURL == "" {
		apiURL = "https://api.github.com"
	}
	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second
	return &Client{
		apiURL:      strings.TrimRight(apiURL, "/"),
		pat:         pat,
		defaultRepo: cfg.Repo,
		httpClient:  httpClient,
	}
}

// Available returns true if the client is properly configured.
func (c *Client) Available() bool {
	return c.pat != ""
}

// resolveRepo returns the owner/repo, using defaultRepo as fallback.
func (c *Client) resolveRepo(ownerRepo string) string {
	if ownerRepo != "" {
		return ownerRepo
	}
	return c.defaultRepo
}

// GetFileContents retrieves the raw contents of a file from a repo.
func (c *Client) GetFileContents(ctx context.Context, ownerRepo, path, ref string) (*FileContent, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}

	url := fmt.Sprintf("%s/repos/%s/contents/%s", c.apiURL, repo, path)
	if ref != "" {
		url += "?ref=" + ref
	}

	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Name    string `json:"name"`
		Path    string `json:"path"`
		SHA     string `json:"sha"`
		Size    int    `json:"size"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse file contents: %w", err)
	}

	// Content is base64 encoded; decode it
	decoded := raw.Content
	if strings.Contains(decoded, "\n") {
		// GitHub returns base64 with newlines
		decoded = strings.ReplaceAll(decoded, "\n", "")
	}

	return &FileContent{
		Path:    raw.Path,
		Name:    raw.Name,
		Content: decoded,
		SHA:     raw.SHA,
		Size:    raw.Size,
	}, nil
}

// CountPullRequests returns the real total count of PRs in a given state using the GitHub Search API.
func (c *Client) CountPullRequests(ctx context.Context, ownerRepo, state string) (int, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return 0, fmt.Errorf("repo required (format: owner/repo)")
	}
	if state == "" {
		state = "open"
	}
	q := fmt.Sprintf("repo:%s type:pr is:%s", repo, state)
	apiURL := fmt.Sprintf("%s/search/issues?q=%s&per_page=1", c.apiURL, url.QueryEscape(q))
	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		// Fallback: list with high limit and count
		prs, err2 := c.ListPullRequests(ctx, ownerRepo, state, 100)
		if err2 != nil {
			return 0, err
		}
		return len(prs), nil
	}
	var resp struct {
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	return resp.TotalCount, nil
}

// CountRecentCommits returns the count of commits in the last N days using the GitHub Search API.
func (c *Client) CountRecentCommits(ctx context.Context, ownerRepo string, days int) (int, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return 0, fmt.Errorf("repo required (format: owner/repo)")
	}
	if days <= 0 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	q := fmt.Sprintf("repo:%s committer-date:>%s", repo, since)
	apiURL := fmt.Sprintf("%s/search/commits?q=%s&per_page=1", c.apiURL, url.QueryEscape(q))
	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		// Fallback: list recent commits
		commits, err2 := c.GetRecentCommits(ctx, ownerRepo, "", 100)
		if err2 != nil {
			return 0, err
		}
		return len(commits), nil
	}
	var resp struct {
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	return resp.TotalCount, nil
}

// GetWorkflowRunStats returns total workflow run count and success count for a repo.
// Uses the GitHub Actions API total_count field for accurate totals.
func (c *Client) GetWorkflowRunStats(ctx context.Context, ownerRepo string, fetchLimit int) (total int, successes int, runs []WorkflowRun, err error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return 0, 0, nil, fmt.Errorf("no repository specified")
	}
	if fetchLimit <= 0 {
		fetchLimit = 100
	}

	apiURL := fmt.Sprintf("%s/repos/%s/actions/runs?per_page=%d", c.apiURL, repo, fetchLimit)
	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		return 0, 0, nil, err
	}

	var resp struct {
		TotalCount int `json:"total_count"`
		Runs       []struct {
			ID         int       `json:"id"`
			Name       string    `json:"name"`
			Status     string    `json:"status"`
			Conclusion *string   `json:"conclusion"`
			HeadBranch string    `json:"head_branch"`
			Event      string    `json:"event"`
			HTMLURL    string    `json:"html_url"`
			CreatedAt  time.Time `json:"created_at"`
			UpdatedAt  time.Time `json:"updated_at"`
			Actor      struct {
				Login string `json:"login"`
			} `json:"actor"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, 0, nil, fmt.Errorf("parse workflow runs: %w", err)
	}

	parsed := make([]WorkflowRun, 0, len(resp.Runs))
	successCount := 0
	for _, r := range resp.Runs {
		conclusion := ""
		if r.Conclusion != nil {
			conclusion = *r.Conclusion
		}
		if conclusion == "success" {
			successCount++
		}
		parsed = append(parsed, WorkflowRun{
			ID:         r.ID,
			Name:       r.Name,
			Status:     r.Status,
			Conclusion: conclusion,
			Branch:     r.HeadBranch,
			Event:      r.Event,
			URL:        r.HTMLURL,
			CreatedAt:  r.CreatedAt,
			UpdatedAt:  r.UpdatedAt,
			Actor:      r.Actor.Login,
		})
	}
	return resp.TotalCount, successCount, parsed, nil
}

// GetRecentCommits returns recent commits, optionally filtered by path.
func (c *Client) GetRecentCommits(ctx context.Context, ownerRepo, path string, count int) ([]Commit, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}
	if count <= 0 {
		count = 10
	}

	url := fmt.Sprintf("%s/repos/%s/commits?per_page=%d", c.apiURL, repo, count)
	if path != "" {
		url += "&path=" + path
	}

	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message string `json:"message"`
			Author  struct {
				Name string `json:"name"`
				Date string `json:"date"`
			} `json:"author"`
		} `json:"commit"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse commits: %w", err)
	}

	commits := make([]Commit, len(raw))
	for i, r := range raw {
		commits[i] = Commit{
			SHA:     r.SHA[:7],
			Message: strings.Split(r.Commit.Message, "\n")[0],
			Author:  r.Commit.Author.Name,
			Date:    r.Commit.Author.Date,
			URL:     r.HTMLURL,
		}
	}
	return commits, nil
}

// CompareBranches returns the diff between two branches/commits.
func (c *Client) CompareBranches(ctx context.Context, ownerRepo, base, head string) (string, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return "", fmt.Errorf("repo required (format: owner/repo)")
	}

	url := fmt.Sprintf("%s/repos/%s/compare/%s...%s", c.apiURL, repo, base, head)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return "", err
	}

	var raw struct {
		Status   string `json:"status"`
		AheadBy  int    `json:"ahead_by"`
		BehindBy int    `json:"behind_by"`
		Files    []struct {
			Filename string `json:"filename"`
			Status   string `json:"status"`
			Patch    string `json:"patch"`
		} `json:"files"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("parse compare: %w", err)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Status: %s, Ahead: %d, Behind: %d\n\n", raw.Status, raw.AheadBy, raw.BehindBy))
	for _, f := range raw.Files {
		sb.WriteString(fmt.Sprintf("--- %s [%s] ---\n", f.Filename, f.Status))
		if f.Patch != "" {
			sb.WriteString(f.Patch)
			sb.WriteString("\n\n")
		}
	}
	return sb.String(), nil
}

// ListPullRequests lists PRs for a repo, optionally filtered by state.
func (c *Client) ListPullRequests(ctx context.Context, ownerRepo, state string, limit int) ([]PullRequest, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}
	if state == "" {
		state = "open"
	}
	if limit <= 0 {
		limit = 10
	}

	url := fmt.Sprintf("%s/repos/%s/pulls?state=%s&per_page=%d", c.apiURL, repo, state, limit)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		Number  int                    `json:"number"`
		Title   string                 `json:"title"`
		State   string                 `json:"state"`
		User    struct{ Login string } `json:"user"`
		Base    struct{ Ref string }   `json:"base"`
		Head    struct{ Ref string }   `json:"head"`
		HTMLURL string                 `json:"html_url"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse PRs: %w", err)
	}

	prs := make([]PullRequest, len(raw))
	for i, r := range raw {
		prs[i] = PullRequest{
			Number: r.Number,
			Title:  r.Title,
			State:  r.State,
			Author: r.User.Login,
			Base:   r.Base.Ref,
			Head:   r.Head.Ref,
			URL:    r.HTMLURL,
		}
	}
	return prs, nil
}

// ListIssues lists issues for a repository.
func (c *Client) ListIssues(ctx context.Context, ownerRepo, state string, limit int) ([]Issue, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}
	if state == "" {
		state = "open"
	}
	if limit <= 0 {
		limit = 10
	}

	url := fmt.Sprintf("%s/repos/%s/issues?state=%s&per_page=%d", c.apiURL, repo, state, limit)
	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		Number  int                     `json:"number"`
		Title   string                  `json:"title"`
		State   string                  `json:"state"`
		User    struct{ Login string }  `json:"user"`
		HTMLURL string                  `json:"html_url"`
		Labels  []struct{ Name string } `json:"labels"`
		PR      *struct{}               `json:"pull_request"` // non-nil means it's a PR, not an issue
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse issues: %w", err)
	}

	issues := make([]Issue, 0, len(raw))
	for _, r := range raw {
		if r.PR != nil {
			continue // skip pull requests (GitHub returns PRs in issues endpoint)
		}
		labels := make([]string, len(r.Labels))
		for j, l := range r.Labels {
			labels[j] = l.Name
		}
		issues = append(issues, Issue{
			Number: r.Number,
			Title:  r.Title,
			State:  r.State,
			Author: r.User.Login,
			URL:    r.HTMLURL,
			Labels: labels,
		})
	}
	return issues, nil
}

// CreateIssue creates a GitHub issue. Returns the issue URL.
func (c *Client) CreateIssue(ctx context.Context, ownerRepo, title, description string, labels []string) (string, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return "", fmt.Errorf("repo required (format: owner/repo)")
	}

	payload := map[string]interface{}{
		"title": title,
		"body":  description,
	}
	if len(labels) > 0 {
		payload["labels"] = labels
	}

	body, err := c.doPost(ctx, fmt.Sprintf("%s/repos/%s/issues", c.apiURL, repo), payload)
	if err != nil {
		return "", err
	}

	var result struct {
		HTMLURL string `json:"html_url"`
	}
	json.Unmarshal(body, &result)
	return result.HTMLURL, nil
}

// PRDetail holds extended info about a single pull request.
type PRDetail struct {
	Number       int    `json:"number"`
	Title        string `json:"title"`
	State        string `json:"state"`
	Author       string `json:"author"`
	Base         string `json:"base"`
	Head         string `json:"head"`
	URL          string `json:"url"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	ChangedFiles int    `json:"changed_files"`
	Mergeable    *bool  `json:"mergeable"`
	Body         string `json:"body"`
	MergedAt     string `json:"merged_at,omitempty"`
}

// PRFile represents a single file changed in a pull request.
type PRFile struct {
	Filename  string `json:"filename"`
	Status    string `json:"status"` // added, removed, modified, renamed
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Changes   int    `json:"changes"`
	Patch     string `json:"patch,omitempty"`
	PrevName  string `json:"previous_filename,omitempty"`
}

// GetPRDetail fetches detailed information about a specific PR.
func (c *Client) GetPRDetail(ctx context.Context, ownerRepo string, prNumber int) (*PRDetail, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}

	body, err := c.doGet(ctx, fmt.Sprintf("%s/repos/%s/pulls/%d", c.apiURL, repo, prNumber))
	if err != nil {
		return nil, err
	}

	var raw struct {
		Number       int                    `json:"number"`
		Title        string                 `json:"title"`
		State        string                 `json:"state"`
		User         struct{ Login string } `json:"user"`
		Base         struct{ Ref string }   `json:"base"`
		Head         struct{ Ref string }   `json:"head"`
		HTMLURL      string                 `json:"html_url"`
		Additions    int                    `json:"additions"`
		Deletions    int                    `json:"deletions"`
		ChangedFiles int                    `json:"changed_files"`
		Mergeable    *bool                  `json:"mergeable"`
		Body         string                 `json:"body"`
		MergedAt     *string                `json:"merged_at"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse PR detail: %w", err)
	}

	mergedAt := ""
	if raw.MergedAt != nil {
		mergedAt = *raw.MergedAt
	}

	// Provide a more descriptive state: GitHub returns "closed" for both
	// closed-without-merge and merged PRs. Distinguish them.
	state := raw.State
	if state == "closed" && mergedAt != "" {
		state = "merged"
	}

	return &PRDetail{
		Number:       raw.Number,
		Title:        raw.Title,
		State:        state,
		Author:       raw.User.Login,
		Base:         raw.Base.Ref,
		Head:         raw.Head.Ref,
		URL:          raw.HTMLURL,
		Additions:    raw.Additions,
		Deletions:    raw.Deletions,
		ChangedFiles: raw.ChangedFiles,
		Mergeable:    raw.Mergeable,
		Body:         raw.Body,
		MergedAt:     mergedAt,
	}, nil
}

// GetPRFiles returns the list of files changed in a specific PR.
func (c *Client) GetPRFiles(ctx context.Context, ownerRepo string, prNumber int) ([]PRFile, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}

	// Paginate — GitHub returns max 30 per page for PR files
	var allFiles []PRFile
	page := 1
	for {
		url := fmt.Sprintf("%s/repos/%s/pulls/%d/files?per_page=100&page=%d", c.apiURL, repo, prNumber, page)
		body, err := c.doGet(ctx, url)
		if err != nil {
			return nil, err
		}

		var raw []struct {
			Filename         string `json:"filename"`
			Status           string `json:"status"`
			Additions        int    `json:"additions"`
			Deletions        int    `json:"deletions"`
			Changes          int    `json:"changes"`
			Patch            string `json:"patch"`
			PreviousFilename string `json:"previous_filename"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("parse PR files: %w", err)
		}
		if len(raw) == 0 {
			break
		}

		for _, r := range raw {
			allFiles = append(allFiles, PRFile{
				Filename:  r.Filename,
				Status:    r.Status,
				Additions: r.Additions,
				Deletions: r.Deletions,
				Changes:   r.Changes,
				Patch:     r.Patch,
				PrevName:  r.PreviousFilename,
			})
		}

		if len(raw) < 100 {
			break
		}
		page++
	}

	return allFiles, nil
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
	jsonBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req)
}

func (c *Client) doRequest(req *http.Request) ([]byte, error) {
	req.Header.Set("Authorization", "token "+c.pat)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github API error (%d): %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// WorkflowRun represents a GitHub Actions workflow run.
type WorkflowRun struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Branch     string    `json:"head_branch"`
	Event      string    `json:"event"`
	URL        string    `json:"html_url"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Actor      string    `json:"actor"`
}

// ── Code Search & Browse ────────────────────────────────────────────────────

// CodeSearchResult represents a single code search match from GitHub.
type CodeSearchResult struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	SHA        string `json:"sha"`
	HTMLURL    string `json:"html_url"`
	Repository string `json:"repository"`
	Score      float64 `json:"score"`
	TextMatch  string `json:"text_match"` // fragment containing the match
}

// TreeEntry represents a single node in a repo's file tree.
type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"` // "blob" or "tree"
	SHA  string `json:"sha"`
	Size int    `json:"size,omitempty"`
	URL  string `json:"url,omitempty"`
}

// SearchCode searches for code in a repository using the GitHub Code Search API.
// Returns matching files with text fragments. page is 1-indexed; perPage max 100.
func (c *Client) SearchCode(ctx context.Context, ownerRepo, query string, page, perPage int) (results []CodeSearchResult, totalCount int, err error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, 0, fmt.Errorf("repo required (format: owner/repo)")
	}
	if perPage <= 0 || perPage > 100 {
		perPage = 30
	}
	if page <= 0 {
		page = 1
	}

	q := fmt.Sprintf("repo:%s %s", repo, query)
	apiURL := fmt.Sprintf("%s/search/code?q=%s&per_page=%d&page=%d",
		c.apiURL, url.QueryEscape(q), perPage, page)

	req, err := http.NewRequestWithContext(ctx, "GET", apiURL, nil)
	if err != nil {
		return nil, 0, err
	}
	// Enable text-match metadata for highlighted fragments
	req.Header.Set("Accept", "application/vnd.github.text-match+json")
	req.Header.Set("Authorization", "token "+c.pat)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("code search request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, fmt.Errorf("code search API error (%d): %s", resp.StatusCode, string(body))
	}

	var searchResp struct {
		TotalCount int `json:"total_count"`
		Items      []struct {
			Name       string  `json:"name"`
			Path       string  `json:"path"`
			SHA        string  `json:"sha"`
			Score      float64 `json:"score"`
			HTMLURL    string  `json:"html_url"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
			TextMatches []struct {
				Fragment string `json:"fragment"`
			} `json:"text_matches"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, 0, fmt.Errorf("parse code search: %w", err)
	}

	for _, item := range searchResp.Items {
		fragment := ""
		if len(item.TextMatches) > 0 {
			fragment = item.TextMatches[0].Fragment
		}
		results = append(results, CodeSearchResult{
			Name:       item.Name,
			Path:       item.Path,
			SHA:        item.SHA,
			HTMLURL:    item.HTMLURL,
			Repository: item.Repository.FullName,
			Score:      item.Score,
			TextMatch:  fragment,
		})
	}
	return results, searchResp.TotalCount, nil
}

// GetRepoTree returns the file/directory tree for a repository at a given ref and path.
// If ref is empty, "HEAD" is used. If path is empty, returns the root tree.
func (c *Client) GetRepoTree(ctx context.Context, ownerRepo, ref, path string) ([]TreeEntry, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, fmt.Errorf("repo required (format: owner/repo)")
	}
	if ref == "" {
		ref = "HEAD"
	}

	// If a path is specified, resolve to the tree SHA first via /repos/:owner/:repo/contents/:path
	if path != "" && path != "." && path != "/" {
		contentsURL := fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s",
			c.apiURL, repo, url.PathEscape(path), url.QueryEscape(ref))
		body, err := c.doGet(ctx, contentsURL)
		if err != nil {
			return nil, fmt.Errorf("resolve path %q: %w", path, err)
		}
		// Contents API returns an array for directories
		var entries []struct {
			Name    string `json:"name"`
			Path    string `json:"path"`
			SHA     string `json:"sha"`
			Size    int    `json:"size"`
			Type    string `json:"type"` // "file" or "dir"
			HTMLURL string `json:"html_url"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, fmt.Errorf("parse directory listing: %w (path=%s)", err, path)
		}
		result := make([]TreeEntry, 0, len(entries))
		for _, e := range entries {
			entryType := "blob"
			if e.Type == "dir" {
				entryType = "tree"
			}
			result = append(result, TreeEntry{
				Path: e.Path,
				Type: entryType,
				SHA:  e.SHA,
				Size: e.Size,
				URL:  e.HTMLURL,
			})
		}
		return result, nil
	}

	// Root: use git trees API with recursive listing
	apiURL := fmt.Sprintf("%s/repos/%s/git/trees/%s?recursive=1", c.apiURL, repo, url.QueryEscape(ref))
	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		return nil, err
	}

	var treeResp struct {
		SHA       string `json:"sha"`
		Truncated bool   `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			SHA  string `json:"sha"`
			Size int    `json:"size"`
			URL  string `json:"url"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(body, &treeResp); err != nil {
		return nil, fmt.Errorf("parse tree: %w", err)
	}

	result := make([]TreeEntry, 0, len(treeResp.Tree))
	for _, t := range treeResp.Tree {
		result = append(result, TreeEntry{
			Path: t.Path,
			Type: t.Type,
			SHA:  t.SHA,
			Size: t.Size,
			URL:  t.URL,
		})
	}
	return result, nil
}

// SearchFiles searches for files by name pattern in a repository.
// Uses the GitHub Search API with filename qualifier.
func (c *Client) SearchFiles(ctx context.Context, ownerRepo, filename string, perPage int) ([]CodeSearchResult, int, error) {
	if perPage <= 0 || perPage > 100 {
		perPage = 30
	}
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, 0, fmt.Errorf("repo required (format: owner/repo)")
	}

	q := fmt.Sprintf("repo:%s filename:%s", repo, filename)
	apiURL := fmt.Sprintf("%s/search/code?q=%s&per_page=%d",
		c.apiURL, url.QueryEscape(q), perPage)

	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		return nil, 0, err
	}

	var searchResp struct {
		TotalCount int `json:"total_count"`
		Items      []struct {
			Name       string `json:"name"`
			Path       string `json:"path"`
			SHA        string `json:"sha"`
			HTMLURL    string `json:"html_url"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, 0, fmt.Errorf("parse file search: %w", err)
	}

	var results []CodeSearchResult
	for _, item := range searchResp.Items {
		results = append(results, CodeSearchResult{
			Name:       item.Name,
			Path:       item.Path,
			SHA:        item.SHA,
			HTMLURL:    item.HTMLURL,
			Repository: item.Repository.FullName,
		})
	}
	return results, searchResp.TotalCount, nil
}

// ListWorkflowRuns returns recent GitHub Actions workflow runs for a repo.
// ListWorkflowRuns returns recent GitHub Actions workflow runs for a repo (single page).
func (c *Client) ListWorkflowRuns(ctx context.Context, ownerRepo string, limit int) ([]WorkflowRun, error) {
	runs, _, err := c.listWorkflowRunsPage(ctx, ownerRepo, limit, 1)
	return runs, err
}

// ListAllWorkflowRuns fetches multiple pages of workflow runs (up to maxPages * 100 items).
// Returns runs and the API total_count.
func (c *Client) ListAllWorkflowRuns(ctx context.Context, ownerRepo string, maxPages int) ([]WorkflowRun, int, error) {
	if maxPages <= 0 {
		maxPages = 5
	}
	var all []WorkflowRun
	apiTotal := 0
	for page := 1; page <= maxPages; page++ {
		runs, total, err := c.listWorkflowRunsPage(ctx, ownerRepo, 100, page)
		if err != nil {
			if len(all) > 0 {
				return all, apiTotal, nil
			}
			return nil, 0, err
		}
		if page == 1 {
			apiTotal = total
		}
		all = append(all, runs...)
		if len(runs) < 100 {
			break // last page
		}
	}
	return all, apiTotal, nil
}

func (c *Client) listWorkflowRunsPage(ctx context.Context, ownerRepo string, perPage, page int) ([]WorkflowRun, int, error) {
	repo := c.resolveRepo(ownerRepo)
	if repo == "" {
		return nil, 0, fmt.Errorf("no repository specified")
	}
	if perPage <= 0 {
		perPage = 20
	}

	apiURL := fmt.Sprintf("%s/repos/%s/actions/runs?per_page=%d&page=%d", c.apiURL, repo, perPage, page)
	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		return nil, 0, err
	}

	var resp struct {
		TotalCount int `json:"total_count"`
		Runs       []struct {
			ID         int       `json:"id"`
			Name       string    `json:"name"`
			Status     string    `json:"status"`
			Conclusion *string   `json:"conclusion"`
			HeadBranch string    `json:"head_branch"`
			Event      string    `json:"event"`
			HTMLURL    string    `json:"html_url"`
			CreatedAt  time.Time `json:"created_at"`
			UpdatedAt  time.Time `json:"updated_at"`
			Actor      struct {
				Login string `json:"login"`
			} `json:"actor"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, fmt.Errorf("parse workflow runs: %w", err)
	}

	runs := make([]WorkflowRun, 0, len(resp.Runs))
	for _, r := range resp.Runs {
		conclusion := ""
		if r.Conclusion != nil {
			conclusion = *r.Conclusion
		}
		runs = append(runs, WorkflowRun{
			ID:         r.ID,
			Name:       r.Name,
			Status:     r.Status,
			Conclusion: conclusion,
			Branch:     r.HeadBranch,
			Event:      r.Event,
			URL:        r.HTMLURL,
			CreatedAt:  r.CreatedAt,
			UpdatedAt:  r.UpdatedAt,
			Actor:      r.Actor.Login,
		})
	}
	return runs, resp.TotalCount, nil
}
