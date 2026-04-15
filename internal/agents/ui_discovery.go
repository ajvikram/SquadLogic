package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/confluence"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
	"github.com/squadlogic/squadlogic/internal/utils"
)

// UIDiscovery crawls web applications to discover pages, elements, and generate test cases.
type UIDiscovery struct {
	BaseAgent
}

// NewUIDiscovery creates a new UIDiscovery agent.
func NewUIDiscovery(eventBus *core.EventBus, deps *Deps) *UIDiscovery {
	return &UIDiscovery{
		BaseAgent: NewBaseAgent(
			"UIDiscovery",
			"Discovers UI pages, links, and interactive elements for test case generation",
			[]string{"ui_crawl", "page_discover", "element_discover", "generate_ui_tests"},
			eventBus,
			deps,
		),
	}
}

// Execute dispatches to the appropriate discovery action.
func (u *UIDiscovery) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	u.setStatus(core.AgentStatusRunning)
	defer u.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	switch action {
	case "crawl":
		return u.crawlPages(ctx, job)
	case "crawl_confluence":
		return u.crawlConfluence(ctx, job)
	case "discover_elements":
		return u.discoverElements(ctx, job)
	case "generate_tests":
		return u.generateUITests(ctx, job)
	default:
		return u.crawlPages(ctx, job)
	}
}

// crawlPages spiders a base URL to find all reachable pages and links.
func (u *UIDiscovery) crawlPages(ctx context.Context, job *core.Job) (*core.Result, error) {
	baseURL, _ := job.Params["url"].(string)
	if baseURL == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url parameter is required"}, nil
	}

	parsed, err := url.Parse(baseURL)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("invalid URL: %v", err)}, nil
	}

	maxPages := 50
	if mp, ok := job.Params["max_pages"].(float64); ok && mp > 0 {
		maxPages = int(mp)
	}

	auth := parseDiscoveryAuth(job.Params)

	// If SSO form login is configured, use Playwright-based crawl (browser session)
	if auth != nil && auth.Strategy == "sso_form" {
		if ensurePlaywright() {
			return u.playwrightCrawl(ctx, baseURL, parsed, maxPages, auth)
		}
		return &core.Result{Status: core.AgentStatusFailed, Error: "SSO form login requires Playwright (npm install playwright)"}, nil
	}

	// Resolve token-based auth for HTTP requests
	var httpAuth *testAuthResult
	if auth != nil && auth.Strategy != "none" && auth.Strategy != "" {
		httpAuth, err = resolveDiscoveryAuth(ctx, u.deps, auth)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("auth failed: %v", err)}, nil
		}
	}

	// Auto-detect Confluence/Jira wiki and use REST API instead of HTML crawl
	if isConfluenceURL(baseURL) {
		client := u.findConfluenceClient(baseURL)
		if client != nil {
			u.emitProgress(ctx, 0.1, "Detected Confluence wiki — using REST API for reliable discovery")
			return u.confluenceCrawl(ctx, client, baseURL, maxPages)
		}
		// No configured client — fall through to Playwright (SSO) or HTTP crawl
		u.emitProgress(ctx, 0.1, "Confluence detected but no API client configured — falling back to browser crawl")
		if auth == nil || auth.Strategy == "" || auth.Strategy == "none" {
			return &core.Result{
				Status: core.AgentStatusFailed,
				Error:  "Confluence wiki detected but no Confluence API client is configured. Either configure Confluence in Settings > Integrations, or use SSO Form Login to crawl through the browser.",
			}, nil
		}
	}

	u.emitProgress(ctx, 0.1, fmt.Sprintf("Crawling %s (max %d pages)", baseURL, maxPages))

	client := security.ProxiedHTTPClient()
	client.Timeout = 15 * time.Second
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}

	visited := make(map[string]bool)
	queue := []string{baseURL}
	var pages []core.DiscoveredPage

	linkRe := regexp.MustCompile(`(?i)(?:href|src)\s*=\s*["']([^"'#]+)["']`)

	for len(queue) > 0 && len(pages) < maxPages {
		select {
		case <-ctx.Done():
			break
		default:
		}

		currentURL := queue[0]
		queue = queue[1:]

		// Normalize URL
		cu, err := url.Parse(currentURL)
		if err != nil || visited[cu.String()] {
			continue
		}
		// Only follow same-origin links under the base path
		if cu.Host != "" && cu.Host != parsed.Host {
			continue
		}
		// Restrict to base URL path prefix
		basePath := strings.TrimRight(parsed.Path, "/")
		cuPath := strings.TrimRight(cu.Path, "/")
		if basePath != "" && cuPath != basePath && !strings.HasPrefix(cu.Path, basePath+"/") {
			continue
		}
		// Resolve relative URLs
		if !cu.IsAbs() {
			cu = parsed.ResolveReference(cu)
		}
		// Skip non-HTTP
		if cu.Scheme != "http" && cu.Scheme != "https" {
			continue
		}
		// Skip assets
		lower := strings.ToLower(cu.Path)
		if strings.HasSuffix(lower, ".css") || strings.HasSuffix(lower, ".js") ||
			strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") ||
			strings.HasSuffix(lower, ".gif") || strings.HasSuffix(lower, ".svg") ||
			strings.HasSuffix(lower, ".ico") || strings.HasSuffix(lower, ".woff") ||
			strings.HasSuffix(lower, ".woff2") || strings.HasSuffix(lower, ".ttf") {
			continue
		}

		normalized := cu.String()
		if visited[normalized] {
			continue
		}
		visited[normalized] = true

		pct := 0.1 + 0.7*float64(len(pages))/float64(maxPages)
		u.emitProgress(ctx, pct, fmt.Sprintf("Discovering page %d: %s", len(pages)+1, cu.Path))

		req, _ := http.NewRequestWithContext(ctx, "GET", normalized, nil)
		req.Header.Set("User-Agent", "SquadLogic-UIDiscovery/1.0")
		req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*")
		if httpAuth != nil {
			applyAuthToRequest(req, httpAuth)
		}

		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		resp.Body.Close()

		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "text/html") && !strings.Contains(ct, "xhtml") {
			continue
		}

		title := extractTitle(string(body))

		// Find links on the page
		var links []string
		matches := linkRe.FindAllStringSubmatch(string(body), -1)
		for _, m := range matches {
			href := strings.TrimSpace(m[1])
			if href == "" || strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "mailto:") {
				continue
			}
			// Parse href properly — may be absolute or relative
			hrefParsed, hErr := url.Parse(href)
			if hErr != nil {
				continue
			}
			resolved := cu.ResolveReference(hrefParsed)
			if resolved.Host == parsed.Host || resolved.Host == "" {
				links = append(links, resolved.String())
				if !visited[resolved.String()] {
					queue = append(queue, resolved.String())
				}
			}
		}

		pages = append(pages, core.DiscoveredPage{
			URL:         normalized,
			Path:        cu.Path,
			Title:       title,
			StatusCode:  resp.StatusCode,
			ContentType: ct,
			Links:       links,
		})
	}

	u.emitProgress(ctx, 0.9, fmt.Sprintf("Found %d pages", len(pages)))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"base_url":   baseURL,
			"page_count": len(pages),
			"pages":      pages,
		},
	}, nil
}

// discoverElements does deep element discovery on selected pages using Playwright.
// Supports both single URL ("url" param) and batch ("urls" param) — batch reuses one browser session.
func (u *UIDiscovery) discoverElements(ctx context.Context, job *core.Job) (*core.Result, error) {
	// Collect URLs — support both single and batch
	var urls []string
	if rawURLs, ok := job.Params["urls"].([]interface{}); ok && len(rawURLs) > 0 {
		for _, ru := range rawURLs {
			if s, ok := ru.(string); ok && s != "" {
				urls = append(urls, s)
			}
		}
	}
	if len(urls) == 0 {
		if pageURL, _ := job.Params["url"].(string); pageURL != "" {
			urls = []string{pageURL}
		}
	}
	if len(urls) == 0 {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url or urls parameter is required"}, nil
	}

	auth := parseDiscoveryAuth(job.Params)

	// Batch SSO discovery — single browser session, login once
	if len(urls) > 1 && auth != nil && auth.Strategy == "sso_form" && ensurePlaywright() {
		u.emitProgress(ctx, 0.1, fmt.Sprintf("Discovering elements on %d pages (single session)…", len(urls)))
		return u.playwrightDiscoverBatchWithSSO(ctx, urls, auth)
	}

	// Single page — use existing path
	pageURL := urls[0]
	u.emitProgress(ctx, 0.2, "Discovering elements on: "+pageURL)
	if ensurePlaywright() {
		return u.playwrightDiscover(ctx, pageURL, auth)
	}
	return u.httpDiscover(ctx, pageURL, auth)
}

// playwrightDiscover uses Playwright to render the page and extract all interactive elements.
func (u *UIDiscovery) playwrightDiscover(ctx context.Context, pageURL string, auth *core.DiscoveryAuth) (*core.Result, error) {
	u.emitProgress(ctx, 0.3, "Running Playwright element discovery")

	// For SSO form login, use a dedicated script that logs in first
	if auth != nil && auth.Strategy == "sso_form" {
		return u.playwrightDiscoverWithSSO(ctx, pageURL, auth)
	}

	// Build auth setup JS for token/cookie-based auth
	authSetup := buildPlaywrightAuthSetup(auth)

	script := fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const results = { elements: [], title: '', url: '' };
  try {
    const browser = await chromium.launch();
    const context = await browser.newContext();
    const page = await context.newPage();
%s
    await page.goto('%s', {waitUntil: 'networkidle', timeout: 30000});
    results.title = await page.title();
    results.url = page.url();

    // Discover interactive elements
    const elements = await page.evaluate(() => {
      const els = [];
      const selectors = [
        'input', 'button', 'select', 'textarea', 'a[href]',
        'form', '[role="button"]', '[role="link"]', '[role="textbox"]',
        '[onclick]', '[type="submit"]', '[contenteditable="true"]'
      ];
      const seen = new Set();
      for (const sel of selectors) {
        document.querySelectorAll(sel).forEach(el => {
          const key = el.outerHTML.slice(0, 200);
          if (seen.has(key)) return;
          seen.add(key);

          const rect = el.getBoundingClientRect();
          if (rect.width === 0 && rect.height === 0) return;

          const tag = el.tagName.toLowerCase();
          const attrs = {};
          for (const a of el.attributes) {
            if (['style', 'class', 'id', 'name', 'type', 'href', 'placeholder', 'value', 'role', 'aria-label', 'data-testid'].includes(a.name)) {
              attrs[a.name] = a.value;
            }
          }

          // Build a unique CSS selector
          let selector = tag;
          if (el.id) selector = '#' + el.id;
          else if (el.getAttribute('data-testid')) selector = '[data-testid="' + el.getAttribute('data-testid') + '"]';
          else if (el.name) selector = tag + '[name="' + el.name + '"]';
          else if (el.className && typeof el.className === 'string') {
            const cls = el.className.trim().split(/\s+/).slice(0, 2).join('.');
            if (cls) selector = tag + '.' + cls;
          }

          els.push({
            tag: tag,
            type: el.type || '',
            id: el.id || '',
            name: el.name || '',
            classes: typeof el.className === 'string' ? el.className : '',
            text: (el.textContent || '').trim().slice(0, 100),
            href: el.href || '',
            placeholder: el.placeholder || '',
            required: el.required || false,
            selector: selector,
            attributes: attrs,
          });
        });
      }
      return els;
    });

    results.elements = elements;
    await browser.close();
    results.success = true;
  } catch(e) {
    results.success = false;
    results.error = e.message;
  }
  console.log(JSON.stringify(results));
})();`, authSetup, pageURL)

	cmd := exec.CommandContext(ctx, "node", "-e", script)
	utils.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Playwright discovery failed: %v\n%s", err, string(out)),
		}, nil
	}

	var result map[string]interface{}
	if jErr := json.Unmarshal(out, &result); jErr != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Failed to parse discovery output: %v", jErr),
		}, nil
	}

	// Convert raw elements to typed structs
	var elements []core.DiscoveredElement
	if rawEls, ok := result["elements"].([]interface{}); ok {
		for _, re := range rawEls {
			if m, ok := re.(map[string]interface{}); ok {
				el := core.DiscoveredElement{
					Tag:         strVal(m, "tag"),
					Type:        strVal(m, "type"),
					ID:          strVal(m, "id"),
					Name:        strVal(m, "name"),
					Classes:     strVal(m, "classes"),
					Text:        strVal(m, "text"),
					Href:        strVal(m, "href"),
					Placeholder: strVal(m, "placeholder"),
					Selector:    strVal(m, "selector"),
				}
				if req, ok := m["required"].(bool); ok {
					el.Required = req
				}
				if attrs, ok := m["attributes"].(map[string]interface{}); ok {
					el.Attributes = make(map[string]string)
					for k, v := range attrs {
						if sv, ok := v.(string); ok {
							el.Attributes[k] = sv
						}
					}
				}
				elements = append(elements, el)
			}
		}
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"url":           pageURL,
			"title":         result["title"],
			"element_count": len(elements),
			"elements":      elements,
			"method":        "playwright",
		},
	}, nil
}

// httpDiscover uses HTTP + regex parsing as a fallback.
func (u *UIDiscovery) httpDiscover(ctx context.Context, pageURL string, auth *core.DiscoveryAuth) (*core.Result, error) {
	client := security.ProxiedHTTPClient()
	client.Timeout = 15 * time.Second

	req, _ := http.NewRequestWithContext(ctx, "GET", pageURL, nil)
	req.Header.Set("User-Agent", "SquadLogic-UIDiscovery/1.0")
	req.Header.Set("Accept", "text/html,*/*")

	// Apply non-SSO auth to HTTP request
	if auth != nil && auth.Strategy != "none" && auth.Strategy != "" && auth.Strategy != "sso_form" {
		httpAuth, _ := resolveDiscoveryAuth(ctx, u.deps, auth)
		if httpAuth != nil {
			applyAuthToRequest(req, httpAuth)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("HTTP error: %v", err)}, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	resp.Body.Close()

	html := string(body)
	var elements []core.DiscoveredElement

	// Extract interactive elements via regex patterns
	patterns := []struct {
		re  string
		tag string
	}{
		{`(?i)<input\b([^>]*)>`, "input"},
		{`(?i)<button\b([^>]*)>(.*?)</button>`, "button"},
		{`(?i)<select\b([^>]*)>`, "select"},
		{`(?i)<textarea\b([^>]*)>`, "textarea"},
		{`(?i)<a\b([^>]*href=[^>]*)>([^<]*)</a>`, "a"},
		{`(?i)<form\b([^>]*)>`, "form"},
	}

	for _, p := range patterns {
		re := regexp.MustCompile(p.re)
		matches := re.FindAllStringSubmatch(html, -1)
		for _, m := range matches {
			attrs := m[1]
			el := core.DiscoveredElement{
				Tag:      p.tag,
				Type:     extractAttr(attrs, "type"),
				ID:       extractAttr(attrs, "id"),
				Name:     extractAttr(attrs, "name"),
				Classes:  extractAttr(attrs, "class"),
				Href:     extractAttr(attrs, "href"),
				Selector: p.tag,
			}
			if el.ID != "" {
				el.Selector = "#" + el.ID
			} else if el.Name != "" {
				el.Selector = p.tag + `[name="` + el.Name + `"]`
			}
			if len(m) > 2 {
				el.Text = strings.TrimSpace(m[2])
			}
			el.Placeholder = extractAttr(attrs, "placeholder")
			el.Required = strings.Contains(attrs, "required")
			elements = append(elements, el)
		}
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"url":           pageURL,
			"title":         extractTitle(html),
			"element_count": len(elements),
			"elements":      elements,
			"method":        "http_regex",
		},
	}, nil
}

// generateUITests creates test cases from discovered pages and elements.
func (u *UIDiscovery) generateUITests(ctx context.Context, job *core.Job) (*core.Result, error) {
	pagesRaw, _ := job.Params["pages"].([]interface{})
	baseURL, _ := job.Params["base_url"].(string)

	if len(pagesRaw) == 0 {
		return &core.Result{Status: core.AgentStatusFailed, Error: "pages parameter is required"}, nil
	}

	u.emitProgress(ctx, 0.2, "Generating UI test cases")

	var testCases []core.TestCase
	for _, pr := range pagesRaw {
		pm, ok := pr.(map[string]interface{})
		if !ok {
			continue
		}
		pageURL := strVal(pm, "url")
		pageTitle := strVal(pm, "title")
		path := strVal(pm, "path")
		if path == "" {
			path = pageURL
		}

		// Page load test
		testCases = append(testCases, core.TestCase{
			ID:          uuid.New().String(),
			Title:       fmt.Sprintf("Page Load: %s", path),
			Description: fmt.Sprintf("Verify page '%s' loads successfully", pageTitle),
			Category:    "ui",
			Tags:        []string{"ui", "page_load", "discovery"},
			Steps: []core.TestStep{
				{Order: 1, Action: fmt.Sprintf("Navigate to %s", pageURL), Expected: "Page loads with status 200", AgentName: "UITester"},
				{Order: 2, Action: "Check page title", Expected: fmt.Sprintf("Title contains '%s'", pageTitle), AgentName: "UITester"},
			},
		})

		// Element-based tests
		if elemRaw, ok := pm["elements"].([]interface{}); ok {
			for _, er := range elemRaw {
				em, ok := er.(map[string]interface{})
				if !ok {
					continue
				}
				tag := strVal(em, "tag")
				selector := strVal(em, "selector")
				name := strVal(em, "name")
				if name == "" {
					name = strVal(em, "id")
				}
				if name == "" {
					name = strVal(em, "text")
				}
				if name == "" {
					name = selector
				}

				switch tag {
				case "input", "textarea":
					inputType := strVal(em, "type")
					testCases = append(testCases, core.TestCase{
						ID:          uuid.New().String(),
						Title:       fmt.Sprintf("Input Field: %s (%s)", name, inputType),
						Description: fmt.Sprintf("Test input field '%s' on %s", name, path),
						Category:    "ui",
						Tags:        []string{"ui", "form", "input", "discovery"},
						Steps: []core.TestStep{
							{Order: 1, Action: fmt.Sprintf("Navigate to %s", pageURL), Expected: "Page loads", AgentName: "UITester"},
							{Order: 2, Action: fmt.Sprintf("Verify element '%s' is visible", selector), Expected: "Element exists and is visible", AgentName: "UITester"},
							{Order: 3, Action: fmt.Sprintf("Type test text into '%s'", selector), Expected: "Text is entered successfully", AgentName: "UITester"},
						},
					})
				case "button":
					testCases = append(testCases, core.TestCase{
						ID:          uuid.New().String(),
						Title:       fmt.Sprintf("Button: %s", name),
						Description: fmt.Sprintf("Test button '%s' on %s", name, path),
						Category:    "ui",
						Tags:        []string{"ui", "button", "discovery"},
						Steps: []core.TestStep{
							{Order: 1, Action: fmt.Sprintf("Navigate to %s", pageURL), Expected: "Page loads", AgentName: "UITester"},
							{Order: 2, Action: fmt.Sprintf("Verify button '%s' is visible", selector), Expected: "Button exists", AgentName: "UITester"},
							{Order: 3, Action: fmt.Sprintf("Click button '%s'", selector), Expected: "Button responds to click", AgentName: "UITester"},
						},
					})
				case "a":
					testCases = append(testCases, core.TestCase{
						ID:          uuid.New().String(),
						Title:       fmt.Sprintf("Link: %s", name),
						Description: fmt.Sprintf("Test link '%s' on %s", name, path),
						Category:    "ui",
						Tags:        []string{"ui", "link", "discovery"},
						Steps: []core.TestStep{
							{Order: 1, Action: fmt.Sprintf("Navigate to %s", pageURL), Expected: "Page loads", AgentName: "UITester"},
							{Order: 2, Action: fmt.Sprintf("Click link '%s'", selector), Expected: "Link navigates successfully", AgentName: "UITester"},
						},
					})
				case "form":
					testCases = append(testCases, core.TestCase{
						ID:          uuid.New().String(),
						Title:       fmt.Sprintf("Form: %s", name),
						Description: fmt.Sprintf("Test form submission on %s", path),
						Category:    "ui",
						Tags:        []string{"ui", "form", "discovery"},
						Steps: []core.TestStep{
							{Order: 1, Action: fmt.Sprintf("Navigate to %s", pageURL), Expected: "Page loads", AgentName: "UITester"},
							{Order: 2, Action: fmt.Sprintf("Fill form '%s' with test data", selector), Expected: "Form fields populated", AgentName: "UITester"},
							{Order: 3, Action: "Submit form", Expected: "Form submits without errors", AgentName: "UITester"},
						},
					})
				}
			}
		}
	}

	u.emitProgress(ctx, 0.9, fmt.Sprintf("Generated %d UI test cases", len(testCases)))

	_ = baseURL
	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"test_case_count": len(testCases),
			"test_cases":      testCases,
		},
	}, nil
}

// ── Confluence/Jira Wiki Discovery ──

// isConfluenceURL detects if a URL belongs to a Confluence/Jira wiki.
func isConfluenceURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	patterns := []string{
		"/wiki/", "/wiki/spaces/", "/display/", "/pages/viewpage.action",
		"/confluence/", "confluence.", "atlassian.net/wiki",
	}
	for _, p := range patterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// findConfluenceClient finds a matching Confluence client from the configured clients.
func (u *UIDiscovery) findConfluenceClient(targetURL string) *confluence.Client {
	if u.deps == nil || u.deps.ConfluMap == nil {
		return nil
	}
	parsed, _ := url.Parse(targetURL)
	if parsed == nil {
		return nil
	}
	// Try to match by host
	for _, client := range u.deps.ConfluMap {
		if !client.Available() {
			continue
		}
		clientURL, _ := url.Parse(client.BaseURL())
		if clientURL != nil && clientURL.Host == parsed.Host {
			return client
		}
	}
	// Return first available if only one configured
	if len(u.deps.ConfluMap) == 1 {
		for _, client := range u.deps.ConfluMap {
			if client.Available() {
				return client
			}
		}
	}
	return nil
}

// crawlConfluence is the explicit API action for Confluence discovery.
func (u *UIDiscovery) crawlConfluence(ctx context.Context, job *core.Job) (*core.Result, error) {
	spaceKey, _ := job.Params["space_key"].(string)
	baseURL, _ := job.Params["url"].(string)

	maxPages := 200
	if mp, ok := job.Params["max_pages"].(float64); ok && mp > 0 {
		maxPages = int(mp)
	}

	// Find configured Confluence client
	client := u.findConfluenceClient(baseURL)
	if client == nil {
		// Try to find any available client
		for _, c := range u.deps.ConfluMap {
			if c.Available() {
				client = c
				break
			}
		}
	}

	if client == nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "No Confluence API client configured. Go to Settings → Integrations → Confluence and add your wiki URL, email, and API token.",
		}, nil
	}

	if spaceKey == "" {
		spaceKey = client.SpaceKey()
	}
	if spaceKey == "" {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "space_key is required. Provide the Confluence space key (e.g. 'DEV', 'TEAM') to discover pages.",
		}, nil
	}

	if baseURL == "" {
		baseURL = client.BaseURL()
	}

	return u.confluenceCrawl(ctx, client, baseURL, maxPages)
}

// confluenceCrawl uses the Confluence REST API to discover all pages in a space.
func (u *UIDiscovery) confluenceCrawl(ctx context.Context, client *confluence.Client, baseURL string, maxPages int) (*core.Result, error) {
	// Extract space key from URL if possible
	spaceKey := extractSpaceKeyFromURL(baseURL)
	if spaceKey == "" {
		spaceKey = client.SpaceKey()
	}
	if spaceKey == "" {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "Could not determine space key from URL. Provide space_key parameter or configure a default in Settings.",
		}, nil
	}

	u.emitProgress(ctx, 0.1, fmt.Sprintf("Listing pages in Confluence space '%s' via REST API", spaceKey))

	pages, err := client.ListSpacePages(ctx, spaceKey, maxPages)
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Confluence API error: %v", err),
		}, nil
	}

	u.emitProgress(ctx, 0.5, fmt.Sprintf("Found %d pages, fetching content links…", len(pages)))

	var discoveredPages []core.DiscoveredPage
	for i, p := range pages {
		if ctx.Err() != nil {
			break
		}
		pct := 0.5 + 0.4*float64(i)/float64(len(pages))
		u.emitProgress(ctx, pct, fmt.Sprintf("Reading page %d/%d: %s", i+1, len(pages), p.Title))

		pageURL := p.URL
		if pageURL == "" {
			pageURL = fmt.Sprintf("%s/pages/viewpage.action?pageId=%s", client.BaseURL(), p.ID)
		}

		// Get page content and extract links
		_, links, _ := client.GetPageContent(ctx, p.ID)

		discoveredPages = append(discoveredPages, core.DiscoveredPage{
			URL:        pageURL,
			Path:       fmt.Sprintf("/wiki/spaces/%s/pages/%s", spaceKey, p.ID),
			Title:      p.Title,
			StatusCode: 200,
			ContentType: "text/html",
			Links:      links,
		})
	}

	u.emitProgress(ctx, 0.95, fmt.Sprintf("Discovered %d pages in space '%s'", len(discoveredPages), spaceKey))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"base_url":   client.BaseURL(),
			"space_key":  spaceKey,
			"page_count": len(discoveredPages),
			"pages":      discoveredPages,
			"method":     "confluence_api",
		},
	}, nil
}

// extractSpaceKeyFromURL tries to extract a Confluence space key from the URL.
func extractSpaceKeyFromURL(rawURL string) string {
	// Patterns: /wiki/spaces/SPACEKEY/..., /display/SPACEKEY/..., /confluence/display/SPACEKEY/...
	patterns := []string{
		`/wiki/spaces/([A-Za-z0-9_~-]+)`,
		`/display/([A-Za-z0-9_~-]+)`,
		`/confluence/display/([A-Za-z0-9_~-]+)`,
	}
	for _, p := range patterns {
		re := regexp.MustCompile(p)
		m := re.FindStringSubmatch(rawURL)
		if len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

// playwrightDiscoverWithSSO logs in via SSO form, then discovers elements on the target page.
func (u *UIDiscovery) playwrightDiscoverWithSSO(ctx context.Context, pageURL string, auth *core.DiscoveryAuth) (*core.Result, error) {
	// Delegate to batch with a single URL
	return u.playwrightDiscoverBatchWithSSO(ctx, []string{pageURL}, auth)
}

// playwrightDiscoverBatchWithSSO logs in via SSO once, then discovers elements on ALL given pages in one browser session.
func (u *UIDiscovery) playwrightDiscoverBatchWithSSO(ctx context.Context, pageURLs []string, auth *core.DiscoveryAuth) (*core.Result, error) {
	u.emitProgress(ctx, 0.1, fmt.Sprintf("SSO login for element discovery (%d pages)…", len(pageURLs)))

	loginURL := auth.LoginURL
	if loginURL == "" {
		loginURL = pageURLs[0]
	}
	usernameField := auth.UsernameField
	if usernameField == "" {
		usernameField = `input[type="email"], input[name="username"], input[name="email"], #username, #email, input[name="loginfmt"], input[name="user"], input[name="userid"], input[name="j_username"], input[name="login"]`
	}
	passwordField := auth.PasswordField
	if passwordField == "" {
		passwordField = `input[type="password"], input[name="password"], #password, #passwordInput, input[name="j_password"], input[name="passwd"]`
	}
	submitButton := auth.SubmitButton
	if submitButton == "" {
		submitButton = `button[type="submit"], input[type="submit"], #submitButton, #idSIButton9, button.btn-primary, .login-button, button:has-text("Sign in"), button:has-text("Log in"), button:has-text("Login"), #loginButton`
	}

	headlessJS := "true"
	if auth.ShowBrowser {
		headlessJS = "false"
	}

	// Build JSON array of URLs to pass into the script
	urlsJSON, _ := json.Marshal(pageURLs)

	// Determine domain for session persistence
	sessionDomain := ""
	if parsedURL, pErr := url.Parse(pageURLs[0]); pErr == nil {
		sessionDomain = parsedURL.Host
	}

	// Check for a saved SSO session
	savedSessionJSON := ""
	if sessionDomain != "" {
		if sess := u.loadSSOSession(sessionDomain); sess != nil {
			savedSessionJSON = sess.StorageState
		}
	}

	script := fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const pageUrls = %s;
  const results = { pages: [], login_debug: '', storage_state: '' };
  const savedSession = %q;
  try {
    const browser = await chromium.launch({ headless: %s, args: ['--disable-blink-features=AutomationControlled'] });
    const ctxOpts = {
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36',
      viewport: { width: 1280, height: 720 },
      ignoreHTTPSErrors: true,
    };
    if (savedSession) {
      try { ctxOpts.storageState = JSON.parse(savedSession); results.login_debug += 'Loaded saved session. '; } catch(e) { results.login_debug += 'Bad saved session, ignoring. '; }
    }
    const context = await browser.newContext(ctxOpts);
    const page = await context.newPage();

    // === SSO LOGIN ===
    await page.goto(%q, { waitUntil: 'networkidle', timeout: 45000 });
    await page.waitForTimeout(2000);

    const pageContent = await page.content();
    const needsLogin = pageContent.match(/password|login|sign.?in|auth|sso|username|credential/i);

    if (needsLogin) {
      let usernameFound = false;
      try {
        const uEl = await page.waitForSelector(%q, { timeout: 8000 });
        if (uEl) { await uEl.click(); await uEl.fill(%q); usernameFound = true; results.login_debug += 'Username filled. '; }
      } catch(e) { results.login_debug += 'No username field. '; }

      const passwordSelectors = %q + ', input[name="USER.PASSWORD"], input[name="pf.pass"], input[name="pass"], input[name="passcode"], input[name="credentials.passcode"], #okta-signin-password, .password-field input, input[placeholder*="assword"]';
      const submitSelectors = %q + ', .ping-button, .o-form-button-bar input, #signOnButton, #loginButton2, button.primary, input.primary, button:has-text("Sign On"), button:has-text("Submit"), button:has-text("Continue")';

      try {
        const pEl = await page.$(passwordSelectors);
        if (pEl && await pEl.isVisible()) { await pEl.click(); await pEl.fill(%q); results.login_debug += 'Password visible — filled. '; }
      } catch(e) {}

      if (usernameFound) {
        try {
          const btn = await page.$('input[type="submit"], button[type="submit"], #idSIButton9, #next, .next-button, button:has-text("Next"), button:has-text("Sign in"), button:has-text("Log in")');
          if (btn) {
            await Promise.all([
              page.waitForNavigation({ waitUntil: 'networkidle', timeout: 15000 }).catch(() => {}),
              btn.click()
            ]);
            results.login_debug += 'Clicked submit/next. ';
          } else { await page.keyboard.press('Enter'); }
        } catch(e) {}
        await page.waitForTimeout(3000);
        results.login_debug += 'After submit URL: ' + page.url() + ' ';
        try { await page.waitForLoadState('domcontentloaded', { timeout: 10000 }); } catch(e) {}
        await page.waitForTimeout(1000);
      }

      for (let attempt = 0; attempt < 4; attempt++) {
        try {
          const pEl = await page.waitForSelector(passwordSelectors, { timeout: 8000, state: 'visible' });
          if (pEl) {
            const currentVal = await pEl.inputValue().catch(() => '');
            if (!currentVal) {
              await pEl.click(); await pEl.fill(%q);
              results.login_debug += 'Password filled on IdP page. ';
              await page.waitForTimeout(500);
              try {
                const sBtn = await page.$(submitSelectors);
                if (sBtn && await sBtn.isVisible()) {
                  await Promise.all([
                    page.waitForNavigation({ waitUntil: 'networkidle', timeout: 20000 }).catch(() => {}),
                    sBtn.click()
                  ]);
                } else { await page.keyboard.press('Enter'); }
              } catch(e) { await page.keyboard.press('Enter'); }
              await page.waitForTimeout(3000);
              break;
            } else { break; }
          }
        } catch(e) { if (attempt < 3) await page.waitForTimeout(2000); }
      }
      results.login_debug += 'Post-login URL: ' + page.url() + ' ';

      try {
        const prompt = await page.$('#idSIButton9, #idBtn_Back, button:has-text("Yes"), button:has-text("No"), button:has-text("Continue"), button:has-text("Accept")');
        if (prompt) { await prompt.click(); await page.waitForTimeout(2000); results.login_debug += 'Handled prompt. '; }
      } catch(e) {}
      try { await page.waitForLoadState('networkidle', { timeout: 10000 }); } catch(e) {}

      for (let i = 0; i < 3; i++) {
        const curUrl = page.url();
        if (curUrl.includes('login') || curUrl.includes('sso') || curUrl.includes('auth') || curUrl.includes('signin') || curUrl.includes('adfs') || curUrl.includes('ping') || curUrl.includes('oauth')) {
          await page.waitForTimeout(3000);
          try { await page.waitForLoadState('networkidle', { timeout: 10000 }); } catch(e) {}
          try {
            const extraBtn = await page.$('button[type="submit"], input[type="submit"], #idSIButton9, button:has-text("Yes"), button:has-text("Continue")');
            if (extraBtn && await extraBtn.isVisible()) { await extraBtn.click(); try { await page.waitForNavigation({ waitUntil: 'networkidle', timeout: 10000 }); } catch(e) {} await page.waitForTimeout(1000); }
          } catch(e) {}
        } else { break; }
      }
    }
    results.login_debug += 'Login done. Discovering elements on ' + pageUrls.length + ' pages. ';

    // === DISCOVER ELEMENTS ON EACH PAGE (reusing same session) ===
    for (let pi = 0; pi < pageUrls.length; pi++) {
      const targetUrl = pageUrls[pi];
      try {
        await page.goto(targetUrl, { waitUntil: 'networkidle', timeout: 30000 });
        await page.waitForTimeout(1500);
        const title = await page.title();
        const actualUrl = page.url();

        const elements = await page.evaluate(() => {
          const els = [];
          const selectors = ['input','button','select','textarea','a[href]','form','[role="button"]','[role="link"]','[role="textbox"]','[role="tab"]','[role="tabpanel"]','[role="dialog"]','[role="navigation"]','[role="menu"]','[role="menuitem"]','[onclick]','[type="submit"]','[contenteditable="true"]'];
          const seen = new Set();
          for (const sel of selectors) {
            document.querySelectorAll(sel).forEach(el => {
              const key = el.outerHTML.slice(0, 200);
              if (seen.has(key)) return;
              seen.add(key);
              const rect = el.getBoundingClientRect();
              if (rect.width === 0 && rect.height === 0) return;
              const tag = el.tagName.toLowerCase();
              const attrs = {};
              for (const a of el.attributes) { if (['style','class','id','name','type','href','placeholder','value','role','aria-label','data-testid'].includes(a.name)) attrs[a.name] = a.value; }
              let selector = tag;
              if (el.id) selector = '#' + el.id;
              else if (el.getAttribute('data-testid')) selector = '[data-testid="' + el.getAttribute('data-testid') + '"]';
              else if (el.name) selector = tag + '[name="' + el.name + '"]';
              else if (el.className && typeof el.className === 'string') { const cls = el.className.trim().split(/\s+/).slice(0,2).join('.'); if (cls) selector = tag + '.' + cls; }
              els.push({ tag, type: el.type||'', id: el.id||'', name: el.name||'', classes: typeof el.className==='string'?el.className:'', text: (el.textContent||'').trim().slice(0,100), href: el.href||'', placeholder: el.placeholder||'', required: el.required||false, selector, attributes: attrs });
            });
          }
          return els;
        });

        results.pages.push({ url: targetUrl, actual_url: actualUrl, title, elements, element_count: elements.length });
      } catch(e) {
        results.pages.push({ url: targetUrl, actual_url: '', title: '', elements: [], element_count: 0, error: e.message });
      }
    }

    // Save session state for reuse
    try { results.storage_state = JSON.stringify(await context.storageState()); } catch(e) {}

    await browser.close();
  } catch(e) { results.error = e.message; }
  console.log(JSON.stringify(results));
})();`,
		string(urlsJSON),
		savedSessionJSON,
		headlessJS,
		loginURL,
		usernameField, auth.Username,
		passwordField, submitButton,
		auth.Password,
		auth.Password,
	)

	cmd := exec.CommandContext(ctx, "node", "-e", script)
	utils.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("Playwright SSO element discovery failed: %v\n%s", err, string(out))}, nil
	}

	var rawResult struct {
		Pages []struct {
			URL          string                   `json:"url"`
			ActualURL    string                   `json:"actual_url"`
			Title        string                   `json:"title"`
			Elements     []map[string]interface{}  `json:"elements"`
			ElementCount int                      `json:"element_count"`
			Error        string                   `json:"error"`
		} `json:"pages"`
		Error        string `json:"error"`
		LoginDebug   string `json:"login_debug"`
		StorageState string `json:"storage_state"`
	}
	if jErr := json.Unmarshal(out, &rawResult); jErr != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("Failed to parse output: %v", jErr)}, nil
	}

	// Persist SSO session for reuse
	if rawResult.StorageState != "" && sessionDomain != "" {
		u.saveSSOSession(sessionDomain, rawResult.StorageState)
	}

	// Single-page backward compatibility: return flat result
	if len(pageURLs) == 1 {
		var elements []core.DiscoveredElement
		if len(rawResult.Pages) > 0 {
			elements = parseRawElements(rawResult.Pages[0].Elements)
		}
		title := ""
		if len(rawResult.Pages) > 0 {
			title = rawResult.Pages[0].Title
		}
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusSuccess,
			Data: map[string]interface{}{
				"url":           pageURLs[0],
				"title":         title,
				"element_count": len(elements),
				"elements":      elements,
				"method":        "playwright_sso",
			},
		}, nil
	}

	// Multi-page: return array of page results
	var pages []map[string]interface{}
	for _, rp := range rawResult.Pages {
		elements := parseRawElements(rp.Elements)
		pages = append(pages, map[string]interface{}{
			"url":           rp.URL,
			"title":         rp.Title,
			"elements":      elements,
			"element_count": len(elements),
		})
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"pages":       pages,
			"page_count":  len(pages),
			"method":      "playwright_sso_batch",
			"login_debug": rawResult.LoginDebug,
		},
	}, nil
}

// parseRawElements converts raw JSON element maps to typed DiscoveredElement structs.
func parseRawElements(rawEls []map[string]interface{}) []core.DiscoveredElement {
	var elements []core.DiscoveredElement
	for _, m := range rawEls {
		el := core.DiscoveredElement{
			Tag: strVal(m, "tag"), Type: strVal(m, "type"), ID: strVal(m, "id"),
			Name: strVal(m, "name"), Classes: strVal(m, "classes"), Text: strVal(m, "text"),
			Href: strVal(m, "href"), Placeholder: strVal(m, "placeholder"), Selector: strVal(m, "selector"),
		}
		if req, ok := m["required"].(bool); ok {
			el.Required = req
		}
		if attrs, ok := m["attributes"].(map[string]interface{}); ok {
			el.Attributes = make(map[string]string)
			for k, v := range attrs {
				if sv, ok := v.(string); ok {
					el.Attributes[k] = sv
				}
			}
		}
		elements = append(elements, el)
	}
	return elements
}

// ── Helpers ──

func strVal(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func truncateOutput(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "…(truncated)"
}

func extractAttr(attrs, name string) string {
	re := regexp.MustCompile(fmt.Sprintf(`(?i)%s\s*=\s*["']([^"']*)["']`, regexp.QuoteMeta(name)))
	m := re.FindStringSubmatch(attrs)
	if len(m) > 1 {
		return m[1]
	}
	return ""
}

// ── Auth helpers for discovery ──

// parseDiscoveryAuth extracts DiscoveryAuth from job params.
func parseDiscoveryAuth(params map[string]interface{}) *core.DiscoveryAuth {
	strategy, _ := params["auth_strategy"].(string)
	if strategy == "" || strategy == "none" {
		return nil
	}
	auth := &core.DiscoveryAuth{Strategy: strategy}
	// SSO form fields
	if v, ok := params["login_url"].(string); ok {
		auth.LoginURL = v
	}
	if v, ok := params["username_field"].(string); ok {
		auth.UsernameField = v
	}
	if v, ok := params["password_field"].(string); ok {
		auth.PasswordField = v
	}
	if v, ok := params["submit_button"].(string); ok {
		auth.SubmitButton = v
	}
	if v, ok := params["username"].(string); ok {
		auth.Username = v
	}
	if v, ok := params["password"].(string); ok {
		auth.Password = v
	}
	if v, ok := params["post_login_wait"].(string); ok {
		auth.PostLoginWait = v
	}
	// Cookie / Bearer / Basic
	if v, ok := params["cookie_name"].(string); ok {
		auth.CookieName = v
	}
	if v, ok := params["cookie_value"].(string); ok {
		auth.CookieValue = v
	}
	if v, ok := params["cookie_domain"].(string); ok {
		auth.CookieDomain = v
	}
	if v, ok := params["bearer_token"].(string); ok {
		auth.BearerToken = v
	}
	// OIDC
	if v, ok := params["auth_provider"].(string); ok {
		auth.Provider = v
	}
	if v, ok := params["auth_scopes"].(string); ok {
		auth.Scopes = v
	}
	if v, ok := params["credential_ref"].(string); ok {
		auth.CredentialRef = v
	}
	if v, ok := params["token_injection"].(string); ok {
		auth.TokenInjection = v
	}
	if v, ok := params["show_browser"].(bool); ok {
		auth.ShowBrowser = v
	}
	return auth
}

// resolveDiscoveryAuth converts DiscoveryAuth into testAuthResult for HTTP injection.
func resolveDiscoveryAuth(ctx context.Context, deps *Deps, auth *core.DiscoveryAuth) (*testAuthResult, error) {
	params := map[string]interface{}{
		"auth_strategy": auth.Strategy,
	}
	switch auth.Strategy {
	case "bearer":
		if auth.BearerToken != "" {
			// Direct token — bypass vault
			result := &testAuthResult{
				Headers:        map[string]string{"Authorization": "Bearer " + auth.BearerToken},
				Cookies:        map[string]string{},
				AccessToken:    auth.BearerToken,
				TokenInjection: "header",
			}
			return result, nil
		}
		params["credential_ref"] = auth.CredentialRef
		params["token_injection"] = auth.TokenInjection
	case "cookie":
		params["cookie_name"] = auth.CookieName
		params["cookie_value"] = auth.CookieValue
	case "basic":
		params["credential_ref"] = auth.CredentialRef
	case "oidc":
		params["auth_provider"] = auth.Provider
		params["auth_scopes"] = auth.Scopes
		params["token_injection"] = auth.TokenInjection
		params["cookie_name"] = auth.CookieName
		params["cookie_domain"] = auth.CookieDomain
	}
	return resolveTestAuth(ctx, deps, params)
}

// buildPlaywrightAuthSetup generates JS code to inject auth into a Playwright browser context.
func buildPlaywrightAuthSetup(auth *core.DiscoveryAuth) string {
	if auth == nil || auth.Strategy == "" || auth.Strategy == "none" || auth.Strategy == "sso_form" {
		return ""
	}
	var lines []string
	switch auth.Strategy {
	case "cookie":
		domain := auth.CookieDomain
		lines = append(lines, fmt.Sprintf(
			`    await context.addCookies([{name: %q, value: %q, domain: %q, path: '/'}]);`,
			auth.CookieName, auth.CookieValue, domain))
	case "bearer":
		token := auth.BearerToken
		injection := auth.TokenInjection
		if injection == "" {
			injection = "header"
		}
		switch injection {
		case "header":
			lines = append(lines, fmt.Sprintf(
				`    await page.route('**/*', (route, request) => { route.continue({ headers: { ...request.headers(), 'Authorization': 'Bearer %s' } }); });`,
				token))
		case "cookie":
			cn := auth.CookieName
			if cn == "" {
				cn = "access_token"
			}
			lines = append(lines, fmt.Sprintf(
				`    await context.addCookies([{name: %q, value: %q, domain: %q, path: '/'}]);`,
				cn, token, auth.CookieDomain))
		case "storage":
			lines = append(lines, fmt.Sprintf(
				`    await page.evaluate(() => { localStorage.setItem('access_token', %q); });`,
				token))
		}
	}
	return strings.Join(lines, "\n")
}

// playwrightCrawl uses a Playwright browser session to login via SSO form and then crawl pages.
func (u *UIDiscovery) playwrightCrawl(ctx context.Context, baseURL string, parsed *url.URL, maxPages int, auth *core.DiscoveryAuth) (*core.Result, error) {
	u.emitProgress(ctx, 0.05, "Launching browser for SSO login…")

	loginURL := auth.LoginURL
	if loginURL == "" {
		loginURL = baseURL // Navigate to base URL which will redirect to SSO
	}
	usernameField := auth.UsernameField
	if usernameField == "" {
		usernameField = `input[type="email"], input[name="username"], input[name="email"], #username, #email, input[name="loginfmt"], input[name="user"], input[name="userid"], input[name="j_username"], input[name="login"]`
	}
	passwordField := auth.PasswordField
	if passwordField == "" {
		passwordField = `input[type="password"], input[name="password"], #password, #passwordInput, input[name="j_password"], input[name="passwd"]`
	}
	submitButton := auth.SubmitButton
	if submitButton == "" {
		submitButton = `button[type="submit"], input[type="submit"], #submitButton, #idSIButton9, button.btn-primary, .login-button, button:has-text("Sign in"), button:has-text("Log in"), button:has-text("Login"), #loginButton`
	}
	postLoginWait := auth.PostLoginWait
	if postLoginWait == "" {
		postLoginWait = "body"
	}

	// Build the Node.js script for SSO login + crawl
	headlessJS := "true"
	if auth.ShowBrowser {
		headlessJS = "false"
	}

	// Check for a saved SSO session
	savedSessionJSON := ""
	if sess := u.loadSSOSession(parsed.Host); sess != nil {
		savedSessionJSON = sess.StorageState
	}

	script := fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const results = { pages: [], error: '', login_debug: '', storage_state: '' };
  const savedSession = %q;
  try {
    const browser = await chromium.launch({ headless: %s, args: ['--disable-blink-features=AutomationControlled'] });
    const ctxOpts = {
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36',
      viewport: { width: 1280, height: 720 },
      ignoreHTTPSErrors: true,
    };
    if (savedSession) {
      try { ctxOpts.storageState = JSON.parse(savedSession); results.login_debug += 'Loaded saved session. '; } catch(e) { results.login_debug += 'Bad saved session, ignoring. '; }
    }
    const context = await browser.newContext(ctxOpts);
    const page = await context.newPage();

    // === SSO LOGIN PHASE ===
    results.login_debug += 'Navigating to login URL... ';
    await page.goto(%q, { waitUntil: 'networkidle', timeout: 45000 });
    await page.waitForTimeout(2000);
    results.login_debug += 'Current URL: ' + page.url() + ' ';

    // Detect if we need to handle login (check if we're on an SSO page)
    const pageContent = await page.content();
    const needsLogin = pageContent.match(/password|login|sign.?in|auth|sso|username|credential/i);

    if (needsLogin) {
      results.login_debug += 'Login form detected. ';

      // Strategy 1: Try filling username first
      let usernameFound = false;
      try {
        const uSel = %q;
        const uEl = await page.waitForSelector(uSel, { timeout: 8000 });
        if (uEl) {
          await uEl.click();
          await uEl.fill(%q);
          usernameFound = true;
          results.login_debug += 'Username filled. ';
        }
      } catch(e) { results.login_debug += 'No username field found. '; }

      // Adaptive login: handle both single-page and federated SSO flows.
      // Some IdPs (e.g. Entra with tenant config) show email+password on one page.
      // Others show email-only first, then redirect to corporate IdP.
      const passwordSelectors = %q + ', input[name="USER.PASSWORD"], input[name="pf.pass"], input[name="pass"], input[name="passcode"], input[name="credentials.passcode"], #okta-signin-password, .password-field input, input[placeholder*="assword"]';
      const submitSelectors = %q + ', .ping-button, .o-form-button-bar input, #signOnButton, #loginButton2, button.primary, input.primary, a.ping-button, button:has-text("Sign On"), button:has-text("Submit"), button:has-text("Continue")';

      // Phase 1: If password is visible now, fill it (single-page or Entra combined view)
      let initialPasswordFilled = false;
      try {
        const pEl = await page.$(passwordSelectors);
        if (pEl && await pEl.isVisible()) {
          await pEl.click();
          await pEl.fill(%q);
          initialPasswordFilled = true;
          results.login_debug += 'Password visible on initial page — filled. ';
        }
      } catch(e) {}

      // Phase 2: Click submit/next — this either logs in directly OR triggers federated redirect
      if (usernameFound) {
        const urlBefore = page.url();
        try {
          const btn = await page.$('input[type="submit"], button[type="submit"], #idSIButton9, #next, .next-button, button:has-text("Next"), button:has-text("Sign in"), button:has-text("Log in")');
          if (btn) {
            await Promise.all([
              page.waitForNavigation({ waitUntil: 'networkidle', timeout: 15000 }).catch(() => {}),
              btn.click()
            ]);
            results.login_debug += 'Clicked submit/next. ';
          } else {
            await page.keyboard.press('Enter');
            results.login_debug += 'Pressed Enter. ';
          }
        } catch(e) { results.login_debug += 'Submit error: ' + e.message + ' '; }

        await page.waitForTimeout(3000);
        const urlAfter = page.url();
        results.login_debug += 'After submit URL: ' + urlAfter + ' ';
        if (urlBefore !== urlAfter) {
          results.login_debug += 'Redirect detected (federated). ';
        }
        try { await page.waitForLoadState('domcontentloaded', { timeout: 10000 }); } catch(e) {}
        await page.waitForTimeout(1000);
      }

      // Phase 3: After redirect/submit, check for a NEW password field (PingFederate, ADFS, Okta).
      // For federated SSO, the initial password was ignored and we need to enter it on the IdP page.
      let secondPasswordFilled = false;
      for (let attempt = 0; attempt < 4; attempt++) {
        try {
          const pEl = await page.waitForSelector(passwordSelectors, { timeout: 8000, state: 'visible' });
          if (pEl) {
            // Only fill if this is a DIFFERENT page or the password field was cleared
            const currentVal = await pEl.inputValue().catch(() => '');
            if (!currentVal) {
              await pEl.click();
              await pEl.fill(%q);
              secondPasswordFilled = true;
              results.login_debug += 'Password filled on page after redirect (attempt ' + (attempt+1) + '). ';

              // Submit this form
              await page.waitForTimeout(500);
              try {
                const sBtn = await page.$(submitSelectors);
                if (sBtn && await sBtn.isVisible()) {
                  await Promise.all([
                    page.waitForNavigation({ waitUntil: 'networkidle', timeout: 20000 }).catch(() => {}),
                    sBtn.click()
                  ]);
                  results.login_debug += 'Submitted IdP credentials. ';
                } else {
                  await page.keyboard.press('Enter');
                  results.login_debug += 'Pressed Enter on IdP page. ';
                }
              } catch(e) { await page.keyboard.press('Enter'); }
              await page.waitForTimeout(3000);
              break;
            } else {
              // Password field has a value — we already filled it, might be waiting
              results.login_debug += 'Password field already has value. ';
              break;
            }
          }
        } catch(e) {
          if (attempt < 3) {
            await page.waitForTimeout(2000);
          }
        }
      }
      results.login_debug += 'Post-login URL: ' + page.url() + ' ';

      // Handle "Stay signed in?" / "Remember me" prompts (Microsoft Entra)
      try {
        const prompt = await page.$('#idSIButton9, #idBtn_Back, button:has-text("Yes"), button:has-text("No"), button:has-text("Continue"), button:has-text("Accept")');
        if (prompt) {
          await prompt.click();
          await page.waitForTimeout(2000);
          results.login_debug += 'Handled post-login prompt. ';
        }
      } catch(e) {}
      try { await page.waitForLoadState('networkidle', { timeout: 10000 }); } catch(e) {}

      // Handle additional redirect chains (common in enterprise SSO)
      for (let i = 0; i < 3; i++) {
        const curUrl = page.url();
        if (curUrl.includes('login') || curUrl.includes('sso') || curUrl.includes('auth') || curUrl.includes('signin') || curUrl.includes('adfs') || curUrl.includes('ping') || curUrl.includes('oauth')) {
          results.login_debug += 'Still on auth page (' + curUrl.split('/')[2] + '), waiting... ';
          await page.waitForTimeout(3000);
          try { await page.waitForLoadState('networkidle', { timeout: 10000 }); } catch(e) {}

          // Check for another password or submit button (multi-step IdP chains)
          try {
            const extraSubmit = await page.$('button[type="submit"], input[type="submit"], #idSIButton9, button:has-text("Yes"), button:has-text("Continue"), button:has-text("Accept")');
            if (extraSubmit && await extraSubmit.isVisible()) {
              await extraSubmit.click();
              results.login_debug += 'Clicked extra prompt button. ';
              try { await page.waitForNavigation({ waitUntil: 'networkidle', timeout: 10000 }); } catch(e) {}
              await page.waitForTimeout(1000);
            }
          } catch(e) {}
        } else {
          break; // We're past the login pages
        }
      }
    } else {
      results.login_debug += 'No login form detected, already authenticated or no SSO needed. ';
    }

    // Navigate to the actual target URL if we're not there
    const currentUrl = page.url();
    const targetBase = %q;
    if (!currentUrl.startsWith(targetBase)) {
      results.login_debug += 'Navigating to target: ' + targetBase + ' ';
      await page.goto(targetBase, { waitUntil: 'networkidle', timeout: 30000 });
      await page.waitForTimeout(2000);
    }
    results.login_debug += 'Final URL: ' + page.url() + ' ';

    // === CRAWL PHASE ===
    const baseHost = %q;
    const basePath = new URL(targetBase).pathname.replace(/\/$/, '');
    const visited = new Set();
    const queue = [page.url()];
    const maxP = %d;

    // Helper: check if a pathname is under the base path
    function isUnderBase(pathname) {
      if (!basePath || basePath === '') return true;
      const p = pathname.replace(/\/$/, '');
      return p === basePath || p.startsWith(basePath + '/');
    }

    // Helper: normalize URL including hash (for SPA hash-routing)
    function normalizeUrl(urlStr) {
      try {
        const u = new URL(urlStr, targetBase);
        let norm = u.origin + u.pathname;
        if (u.hash && u.hash !== '#' && u.hash !== '#/') norm += u.hash.split('?')[0];
        return norm;
      } catch { return urlStr; }
    }

    // Helper: discover elements on current page
    async function discoverPageElements(pg) {
      return pg.evaluate(() => {
        const els = [];
        const selectors = [
          'button', 'input', 'select', 'textarea', 'a[href]', 'form',
          '[role="button"]', '[role="tab"]', '[role="tabpanel"]', '[role="dialog"]',
          '[role="navigation"]', '[role="menu"]', '[role="menuitem"]',
          '[onclick]', '[type="submit"]', '[contenteditable="true"]',
          '.panel', '.card', '.tab', '.toolbar', '.sidebar', '.modal',
          '[class*="panel"]', '[class*="card"]', '[class*="tab"]', '[class*="toolbar"]',
          'nav', 'header', 'footer', 'aside', 'main', 'section'
        ];
        const seen = new Set();
        for (const sel of selectors) {
          document.querySelectorAll(sel).forEach(el => {
            const key = el.outerHTML.slice(0, 200);
            if (seen.has(key)) return;
            seen.add(key);
            const rect = el.getBoundingClientRect();
            if (rect.width === 0 && rect.height === 0) return;
            const tag = el.tagName.toLowerCase();
            let selector = tag;
            if (el.id) selector = '#' + el.id;
            else if (el.getAttribute('data-testid')) selector = '[data-testid="' + el.getAttribute('data-testid') + '"]';
            else if (el.name) selector = tag + '[name="' + el.name + '"]';
            else if (el.className && typeof el.className === 'string') { const cls = el.className.trim().split(/\s+/).slice(0,2).join('.'); if (cls) selector = tag + '.' + cls; }
            els.push({
              tag, type: el.type||'', id: el.id||'', name: el.name||'',
              classes: typeof el.className==='string'?el.className:'',
              text: (el.textContent||'').trim().slice(0,100),
              href: el.href||'', placeholder: el.placeholder||'',
              role: el.getAttribute('role')||'',
              selector, visible: rect.width > 0 && rect.height > 0
            });
          });
        }
        return els;
      });
    }

    // Helper: extract links from current page DOM
    async function extractPageLinks(pg) {
      return pg.evaluate(({bHost, bPath}) => {
        const allLinks = new Set();
        document.querySelectorAll('a[href]').forEach(a => {
          if (a.href && !a.href.startsWith('javascript:') && !a.href.startsWith('mailto:')) allLinks.add(a.href);
        });
        document.querySelectorAll('[routerlink], [ng-href], [data-href], [to]').forEach(el => {
          const link = el.getAttribute('routerlink') || el.getAttribute('ng-href') || el.getAttribute('data-href') || el.getAttribute('to');
          if (link) { try { allLinks.add(new URL(link, window.location.origin).href); } catch {} }
        });
        document.querySelectorAll('nav a, [class*="sidebar"] a, [class*="menu"] a, [class*="nav"] a, [role="navigation"] a').forEach(a => {
          if (a.href) allLinks.add(a.href);
        });
        return Array.from(allLinks).filter(h => {
          try {
            const u = new URL(h);
            const p = u.pathname.replace(/\/$/, '');
            return u.hostname === bHost && (p === bPath || u.pathname.startsWith(bPath + '/'));
          } catch { return false; }
        });
      }, {bHost: baseHost, bPath: basePath});
    }

    // Helper: capture screenshot
    async function captureScreenshot(pg) {
      try {
        const buf = await pg.screenshot({ type: 'jpeg', quality: 50, fullPage: false });
        return buf.toString('base64');
      } catch { return ''; }
    }

    // Helper: record a page into results
    async function recordPage(pg, pageUrl) {
      const pu = new URL(pageUrl, targetBase);
      const norm = normalizeUrl(pageUrl);
      if (visited.has(norm)) return false;
      if (pu.hostname !== baseHost || !isUnderBase(pu.pathname)) return false;
      visited.add(norm);
      const title = await pg.title().catch(() => '');
      const elements = await discoverPageElements(pg).catch(() => []);
      const links = await extractPageLinks(pg).catch(() => []);
      const screenshot = await captureScreenshot(pg);
      results.pages.push({
        url: norm, path: pu.pathname + (pu.hash || ''),
        title, status_code: 200, content_type: 'text/html',
        links, screenshot, elements, element_count: elements.length,
      });
      // Queue extracted links
      for (const link of links) {
        try {
          const ln = normalizeUrl(link);
          const lp = new URL(link, norm);
          if (lp.hostname === baseHost && isUnderBase(lp.pathname) && !visited.has(ln)) queue.push(link);
        } catch {}
      }
      return true;
    }

    // Helper: inject history API monitoring
    async function injectHistoryPatch(pg) {
      await pg.evaluate(() => {
        if (window.__spaPatched) return;
        window.__spaPatched = true;
        window.__spaRoutes = window.__spaRoutes || [];
        const origPush = history.pushState.bind(history);
        const origReplace = history.replaceState.bind(history);
        history.pushState = function(state, title, url) {
          if (url) window.__spaRoutes.push(url.toString());
          return origPush(state, title, url);
        };
        history.replaceState = function(state, title, url) {
          if (url) window.__spaRoutes.push(url.toString());
          return origReplace(state, title, url);
        };
        window.addEventListener('popstate', () => {
          window.__spaRoutes.push(window.location.href);
        });
      }).catch(() => {});
    }

    // === SPA ROUTE DISCOVERY INFRASTRUCTURE ===
    const discoveredRoutes = new Set();

    // Intercept JS bundles to extract route definitions
    page.on('response', async (response) => {
      try {
        const rurl = response.url();
        if (!rurl.match(/\.js(\?|$)/) || response.status() !== 200) return;
        const ct = response.headers()['content-type'] || '';
        if (ct && !ct.includes('javascript') && !ct.includes('ecmascript')) return;
        const text = await response.text();
        if (text.length > 2000000) return;
        const routePatterns = [
          /path:\s*["'](\/?[a-zA-Z0-9\-_\/:]+)["']/g,
          /routerLink=["'](\/?[a-zA-Z0-9\-_\/:]+)["']/g,
          /to=["'](\/?[a-zA-Z0-9\-_\/:]+)["']/g,
          /navigate\(\s*["'](\/?[a-zA-Z0-9\-_\/:]+)["']/g,
          /redirect:\s*["'](\/?[a-zA-Z0-9\-_\/:]+)["']/g,
        ];
        for (const pat of routePatterns) {
          let m;
          while ((m = pat.exec(text)) !== null) {
            let route = m[1];
            if (!route.startsWith('/')) route = '/' + route;
            if (route.includes(':') || route.includes('*')) continue;
            try {
              const full = new URL(route, targetBase).href;
              const fp = new URL(full);
              const fn = fp.origin + fp.pathname;
              if (fp.hostname === baseHost && isUnderBase(fp.pathname) && !visited.has(fn)) {
                discoveredRoutes.add(fn);
              }
            } catch {}
          }
        }
      } catch {}
    });

    // Inject history monitoring on initial page
    await injectHistoryPatch(page);

    while (queue.length > 0 && results.pages.length < maxP) {
      const url = queue.shift();
      let parsed;
      try { parsed = new URL(url, targetBase); } catch { continue; }
      const normalized = normalizeUrl(url);
      if (visited.has(normalized)) continue;
      if (parsed.hostname !== baseHost) continue;
      if (!isUnderBase(parsed.pathname)) continue;
      const lower = parsed.pathname.toLowerCase();
      if (/\.(css|js|png|jpg|gif|svg|ico|woff2?|ttf|pdf|zip|map|json)$/.test(lower)) continue;

      try {
        // For SPAs: first page is already loaded, just extract links
        if (results.pages.length === 0 && page.url().startsWith(parsed.origin)) {
          if (normalizeUrl(page.url()) !== normalized) {
            await page.goto(url, { waitUntil: 'networkidle', timeout: 20000 });
          }
        } else {
          await page.goto(url, { waitUntil: 'networkidle', timeout: 20000 });
        }
        await page.waitForTimeout(1000);
        await injectHistoryPatch(page);

        // Check if the SPA redirected us somewhere else
        const actualUrl = page.url();
        const actualNorm = normalizeUrl(actualUrl);
        // Record under the actual URL we landed on
        if (visited.has(actualNorm)) { visited.add(normalized); continue; }

        // Record this page
        await recordPage(page, actualUrl);
        if (actualNorm !== normalized) visited.add(normalized);

        // === SPA ROUTE DISCOVERY: Click navigation elements ===
        const beforeClickUrl = page.url();
        const navSels = 'nav a, nav button, [role="menuitem"], [role="tab"], [class*="sidebar"] a, [class*="sidebar"] button, [class*="nav-"] a, [class*="nav_"] a, [routerlink], a[class*="menu"], button[class*="menu"], [class*="mat-tab"], [class*="ant-menu"], li[class*="nav"] a, [data-toggle="tab"], [class*="MuiTab"], [class*="p-menuitem"] a';
        try {
          const navEls = await page.$$(navSels);
          let clicks = 0;
          const maxClicks = 30;
          for (const el of navEls) {
            if (clicks >= maxClicks || results.pages.length >= maxP) break;
            try {
              const vis = await el.isVisible().catch(() => false);
              if (!vis) continue;
              const elHref = await el.getAttribute('href').catch(() => '');
              if (elHref && elHref.startsWith('http') && !elHref.includes(baseHost)) continue;
              const urlPre = page.url();
              await el.click({ timeout: 3000 }).catch(() => {});
              await page.waitForTimeout(1200);
              const urlPost = page.url();
              clicks++;

              if (urlPost !== urlPre && normalizeUrl(urlPost) !== normalizeUrl(urlPre)) {
                const clickedNorm = normalizeUrl(urlPost);
                const clickedParsed = new URL(urlPost);
                if (clickedParsed.hostname === baseHost && isUnderBase(clickedParsed.pathname) && !visited.has(clickedNorm)) {
                  // Record this SPA page RIGHT NOW while it's rendered
                  results.login_debug += 'SPA click: ' + clickedNorm + ' ';
                  await injectHistoryPatch(page);
                  await recordPage(page, urlPost);
                }
                // Navigate back to continue clicking other nav elements
                if (normalizeUrl(page.url()) !== normalizeUrl(beforeClickUrl)) {
                  await page.goto(beforeClickUrl, { waitUntil: 'networkidle', timeout: 15000 }).catch(() => {});
                  await page.waitForTimeout(800);
                  await injectHistoryPatch(page);
                }
              }
            } catch(clickErr) {
              if (normalizeUrl(page.url()) !== normalizeUrl(beforeClickUrl)) {
                await page.goto(beforeClickUrl, { waitUntil: 'networkidle', timeout: 15000 }).catch(() => {});
                await page.waitForTimeout(500);
                await injectHistoryPatch(page);
              }
            }
          }
        } catch(navErr) {}

        // Collect routes captured by History API patches — add to queue as fallback
        try {
          const histRoutes = await page.evaluate(() => {
            const routes = window.__spaRoutes || [];
            window.__spaRoutes = [];
            return routes;
          });
          for (const r of histRoutes) {
            try {
              const ru = new URL(r, beforeClickUrl);
              const rn = normalizeUrl(r);
              if (ru.hostname === baseHost && isUnderBase(ru.pathname) && !visited.has(rn)) {
                queue.push(ru.href);
              }
            } catch {}
          }
        } catch {}

        // Add JS-bundle-discovered routes to the queue as fallback
        for (const route of discoveredRoutes) {
          if (!visited.has(route)) {
            queue.push(route);
          }
        }
        discoveredRoutes.clear();
      } catch(e) {
        // Skip pages that timeout or error
        visited.add(normalized);
        results.login_debug += 'Error visiting ' + normalized + ': ' + e.message + ' ';
      }
    }

    // Save session state for reuse
    try { results.storage_state = JSON.stringify(await context.storageState()); } catch(e) {}

    await browser.close();
  } catch(e) {
    results.error = e.message;
  }
  console.log(JSON.stringify(results));
})();`,
		savedSessionJSON,
		headlessJS,
		loginURL,
		usernameField, auth.Username,
		passwordField, submitButton,
		auth.Password,
		auth.Password,
		baseURL,
		parsed.Host,
		maxPages,
	)

	u.emitProgress(ctx, 0.1, "Logging in via SSO…")

	cmd := exec.CommandContext(ctx, "node", "-e", script)
	utils.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Playwright SSO crawl failed: %v\n%s", err, string(out)),
		}, nil
	}

	var result struct {
		Pages []struct {
			URL          string   `json:"url"`
			Path         string   `json:"path"`
			Title        string   `json:"title"`
			StatusCode   int      `json:"status_code"`
			ContentType  string   `json:"content_type"`
			Links        []string `json:"links"`
			Screenshot   string   `json:"screenshot"`
			ElementCount int      `json:"element_count"`
			Elements     []struct {
				Tag     string `json:"tag"`
				Type    string `json:"type"`
				ID      string `json:"id"`
				Name    string `json:"name"`
				Classes string `json:"classes"`
				Text    string `json:"text"`
				Href    string `json:"href"`
				Role    string `json:"role"`
				Selector string `json:"selector"`
			} `json:"elements"`
		} `json:"pages"`
		Error        string `json:"error"`
		LoginDebug   string `json:"login_debug"`
		StorageState string `json:"storage_state"`
	}
	if jErr := json.Unmarshal(out, &result); jErr != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Failed to parse crawl output: %v\nRaw: %s", jErr, truncateOutput(string(out), 2000)),
		}, nil
	}

	// Persist SSO session for reuse
	if result.StorageState != "" {
		u.saveSSOSession(parsed.Host, result.StorageState)
	}

	if result.Error != "" && len(result.Pages) == 0 {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("SSO login failed: %s\nDebug: %s", result.Error, result.LoginDebug),
		}, nil
	}

	var pages []core.DiscoveredPage
	for _, p := range result.Pages {
		screenshot := ""
		if p.Screenshot != "" {
			screenshot = "data:image/jpeg;base64," + p.Screenshot
		}
		var elements []core.DiscoveredElement
		for _, e := range p.Elements {
			elements = append(elements, core.DiscoveredElement{
				Tag:     e.Tag,
				Type:    e.Type,
				ID:      e.ID,
				Name:    e.Name,
				Classes: e.Classes,
				Text:    e.Text,
				Href:    e.Href,
				Selector: e.Selector,
			})
		}
		pages = append(pages, core.DiscoveredPage{
			URL:         p.URL,
			Path:        p.Path,
			Title:       p.Title,
			StatusCode:  p.StatusCode,
			ContentType: p.ContentType,
			Links:       p.Links,
			Screenshot:  screenshot,
			Elements:    elements,
		})
	}

	u.emitProgress(ctx, 0.9, fmt.Sprintf("Found %d pages (authenticated)", len(pages)))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"base_url":    baseURL,
			"page_count":  len(pages),
			"pages":       pages,
			"auth_used":   "sso_form",
			"login_debug": result.LoginDebug,
		},
	}, nil
}

// --- SSO Session persistence helpers ---

// sessionKey builds a deterministic filename from a domain.
func sessionKey(domain string) string {
	safe := strings.ReplaceAll(domain, ":", "_")
	safe = strings.ReplaceAll(safe, "/", "_")
	return safe + ".json"
}

// loadSSOSession returns a saved session for the domain if it exists and is not expired.
func (u *UIDiscovery) loadSSOSession(domain string) *core.SSOSession {
	st := u.deps.Store
	if st == nil {
		return nil
	}
	var sess core.SSOSession
	if err := st.LoadJSON("sessions", sessionKey(domain), &sess); err != nil {
		return nil
	}
	if time.Now().After(sess.ExpiresAt) {
		_ = st.DeleteFile("sessions", sessionKey(domain))
		return nil
	}
	return &sess
}

// saveSSOSession persists a Playwright storage state for later reuse.
func (u *UIDiscovery) saveSSOSession(domain, storageStateJSON string) {
	st := u.deps.Store
	if st == nil {
		return
	}
	sess := core.SSOSession{
		Domain:       domain,
		StorageState: storageStateJSON,
		CreatedAt:    time.Now(),
		ExpiresAt:    time.Now().Add(core.SSOSessionTTL),
	}
	_ = st.SaveJSON("sessions", sessionKey(domain), sess)
}
