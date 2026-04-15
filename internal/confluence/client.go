// Package confluence provides a Confluence REST API client for SquadLogic agents.
// Adapted from the MCP server reference at apm0046639-eososs-dn-mcp-servers.
package confluence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/security"
)

// Client interacts with the Confluence REST API.
type Client struct {
	baseURL    string // e.g. https://company.atlassian.net/wiki
	email      string
	apiToken   string
	spaceKey   string
	httpClient *http.Client
}

// Page represents a Confluence page.
type Page struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Space   string `json:"space"`
	Version int    `json:"version"`
	Body    string `json:"body"`
	URL     string `json:"url"`
}

// SearchResult holds CQL search results.
type SearchResult struct {
	Total int    `json:"total"`
	Pages []Page `json:"pages"`
}

// NewClient creates a Confluence client. baseURL should be the wiki URL
// (e.g. https://company.atlassian.net/wiki). If empty, it's derived from jiraURL.
func NewClient(baseURL, jiraURL, email, apiToken, spaceKey string) *Client {
	if baseURL == "" && jiraURL != "" {
		baseURL = strings.TrimRight(jiraURL, "/") + "/wiki"
	}
	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		email:      email,
		apiToken:   apiToken,
		spaceKey:   spaceKey,
		httpClient: httpClient,
	}
}

// Available returns true if the client is properly configured.
func (c *Client) Available() bool {
	return c.baseURL != "" && c.email != "" && c.apiToken != ""
}

// SearchText searches Confluence for pages matching a plain-text query.
// Cleans the input, builds CQL: (title ~ "query" OR text ~ "query"), scoped to space.
func (c *Client) SearchText(ctx context.Context, query string, limit int) (*SearchResult, error) {
	clean := cleanSearchQuery(query)
	if clean == "" {
		return &SearchResult{}, nil
	}
	cql := fmt.Sprintf(`(title ~ %q OR text ~ %q)`, clean, clean)
	if c.spaceKey != "" {
		cql = fmt.Sprintf(`%s AND space = %q`, cql, c.spaceKey)
	}
	cql += " AND type = page"
	return c.SearchPages(ctx, cql, limit)
}

// cleanSearchQuery strips noise words, special characters, and excess whitespace
// from a user message to produce a clean search term for CQL.
func cleanSearchQuery(q string) string {
	// Remove special CQL characters
	replacer := strings.NewReplacer(
		"(", " ", ")", " ", "[", " ", "]", " ",
		"{", " ", "}", " ", "~", " ", "*", " ",
		"?", " ", "!", " ", "\"", " ", "'", " ",
	)
	q = replacer.Replace(q)

	// Remove common noise / command words
	noise := map[string]bool{
		"find": true, "search": true, "show": true, "get": true,
		"list": true, "look": true, "for": true, "the": true,
		"a": true, "an": true, "in": true, "on": true,
		"of": true, "and": true, "or": true, "is": true,
		"are": true, "can": true, "you": true, "me": true,
		"about": true, "from": true, "where": true, "what": true,
		"how": true, "do": true, "does": true, "i": true,
		"my": true, "please": true, "help": true, "with": true,
		"tell": true, "give": true, "related": true, "to": true,
	}
	words := strings.Fields(q)
	var kept []string
	for _, w := range words {
		if !noise[strings.ToLower(w)] {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

// SearchPages searches Confluence using CQL.
func (c *Client) SearchPages(ctx context.Context, cql string, limit int) (*SearchResult, error) {
	if limit <= 0 {
		limit = 10
	}

	apiURL := fmt.Sprintf("%s/rest/api/content/search?cql=%s&limit=%d&expand=space,version",
		c.baseURL, url.QueryEscape(cql), limit)

	body, err := c.doGet(ctx, apiURL)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Size      int `json:"size"`
		TotalSize int `json:"totalSize"`
		Results   []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Type    string `json:"type"`
			Space   struct{ Key string } `json:"space"`
			Version struct{ Number int } `json:"version"`
			Links   struct{ WebUI string `json:"webui"` } `json:"_links"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse search: %w", err)
	}

	result := &SearchResult{Total: raw.TotalSize}
	for _, r := range raw.Results {
		page := Page{
			ID:      r.ID,
			Title:   r.Title,
			Space:   r.Space.Key,
			Version: r.Version.Number,
		}
		if r.Links.WebUI != "" {
			page.URL = c.baseURL + r.Links.WebUI
		}
		result.Pages = append(result.Pages, page)
	}
	return result, nil
}

// GetPage retrieves a Confluence page by ID, including body content.
func (c *Client) GetPage(ctx context.Context, pageID string) (*Page, error) {
	url := fmt.Sprintf("%s/rest/api/content/%s?expand=body.storage,space,version",
		c.baseURL, pageID)

	body, err := c.doGet(ctx, url)
	if err != nil {
		return nil, err
	}

	var raw struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Space   struct{ Key string } `json:"space"`
		Version struct{ Number int } `json:"version"`
		Body    struct {
			Storage struct{ Value string } `json:"storage"`
		} `json:"body"`
		Links struct{ WebUI string `json:"webui"` } `json:"_links"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse page: %w", err)
	}

	page := &Page{
		ID:      raw.ID,
		Title:   raw.Title,
		Space:   raw.Space.Key,
		Version: raw.Version.Number,
		Body:    raw.Body.Storage.Value,
	}
	if raw.Links.WebUI != "" {
		page.URL = c.baseURL + raw.Links.WebUI
	}
	return page, nil
}

// CreatePage creates a new Confluence page. Returns the new page ID.
func (c *Client) CreatePage(ctx context.Context, spaceKey, title, bodyHTML, parentID string) (string, error) {
	if spaceKey == "" {
		spaceKey = c.spaceKey
	}
	if spaceKey == "" {
		return "", fmt.Errorf("space_key required")
	}

	payload := map[string]interface{}{
		"type":  "page",
		"title": title,
		"space": map[string]string{"key": spaceKey},
		"body": map[string]interface{}{
			"storage": map[string]string{
				"value":          bodyHTML,
				"representation": "storage",
			},
		},
	}
	if parentID != "" {
		payload["ancestors"] = []map[string]string{{"id": parentID}}
	}

	respBody, err := c.doPost(ctx, fmt.Sprintf("%s/rest/api/content", c.baseURL), payload)
	if err != nil {
		return "", err
	}

	var result struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("parse create response: %w", err)
	}
	return result.ID, nil
}

// UpdatePage updates an existing page. Version must be currentVersion+1.
func (c *Client) UpdatePage(ctx context.Context, pageID, title, bodyHTML string, version int) error {
	payload := map[string]interface{}{
		"type":    "page",
		"title":   title,
		"version": map[string]int{"number": version},
		"body": map[string]interface{}{
			"storage": map[string]string{
				"value":          bodyHTML,
				"representation": "storage",
			},
		},
	}
	_, err := c.doPut(ctx, fmt.Sprintf("%s/rest/api/content/%s", c.baseURL, pageID), payload)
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
	jsonBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req)
}

func (c *Client) doPut(ctx context.Context, url string, payload interface{}) ([]byte, error) {
	jsonBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "PUT", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req)
}

func (c *Client) doRequest(req *http.Request) ([]byte, error) {
	req.SetBasicAuth(c.email, c.apiToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("confluence request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("confluence API error (%d): %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// ListSpacePages returns all pages in a Confluence space using CQL pagination.
// If spaceKey is empty, it uses the client's default space key.
func (c *Client) ListSpacePages(ctx context.Context, spaceKey string, maxPages int) ([]Page, error) {
	if spaceKey == "" {
		spaceKey = c.spaceKey
	}
	if spaceKey == "" {
		return nil, fmt.Errorf("space_key required for listing pages")
	}
	if maxPages <= 0 {
		maxPages = 200
	}

	var allPages []Page
	start := 0
	limit := 50
	if limit > maxPages {
		limit = maxPages
	}

	for len(allPages) < maxPages {
		cql := fmt.Sprintf("space=%q AND type=page ORDER BY title ASC", spaceKey)
		apiURL := fmt.Sprintf("%s/rest/api/content/search?cql=%s&limit=%d&start=%d&expand=space,version,ancestors",
			c.baseURL, url.QueryEscape(cql), limit, start)

		body, err := c.doGet(ctx, apiURL)
		if err != nil {
			return allPages, fmt.Errorf("list pages: %w", err)
		}

		var raw struct {
			Size    int `json:"size"`
			Results []struct {
				ID        string `json:"id"`
				Title     string `json:"title"`
				Type      string `json:"type"`
				Space     struct{ Key string } `json:"space"`
				Version   struct{ Number int } `json:"version"`
				Links     struct{ WebUI string `json:"webui"` } `json:"_links"`
				Ancestors []struct {
					ID    string `json:"id"`
					Title string `json:"title"`
				} `json:"ancestors"`
			} `json:"results"`
			Links struct {
				Next string `json:"next"`
			} `json:"_links"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return allPages, fmt.Errorf("parse list: %w", err)
		}

		for _, r := range raw.Results {
			page := Page{
				ID:      r.ID,
				Title:   r.Title,
				Space:   r.Space.Key,
				Version: r.Version.Number,
			}
			if r.Links.WebUI != "" {
				page.URL = c.baseURL + r.Links.WebUI
			}
			allPages = append(allPages, page)
		}

		if raw.Size < limit || raw.Links.Next == "" || len(allPages) >= maxPages {
			break
		}
		start += raw.Size
	}

	if len(allPages) > maxPages {
		allPages = allPages[:maxPages]
	}
	return allPages, nil
}

// GetPageContent retrieves page body content by ID and returns both the storage format HTML and extracted text links.
func (c *Client) GetPageContent(ctx context.Context, pageID string) (*Page, []string, error) {
	page, err := c.GetPage(ctx, pageID)
	if err != nil {
		return nil, nil, err
	}

	// Extract links from the storage-format body
	var links []string
	if page.Body != "" {
		// Confluence storage format uses <ac:link> and <a href=...>
		linkPatterns := []string{
			`href="([^"]+)"`,
			`<ri:page ri:content-title="([^"]+)"`,
			`<ri:attachment ri:filename="([^"]+)"`,
		}
		for _, pattern := range linkPatterns {
			re := regexp.MustCompile(pattern)
			matches := re.FindAllStringSubmatch(page.Body, -1)
			for _, m := range matches {
				if len(m) > 1 && m[1] != "" {
					links = append(links, m[1])
				}
			}
		}
	}
	return page, links, nil
}

// BaseURL returns the client's base URL.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// SpaceKey returns the client's default space key.
func (c *Client) SpaceKey() string {
	return c.spaceKey
}
