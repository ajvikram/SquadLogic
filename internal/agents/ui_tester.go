package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
	"github.com/squadlogic/squadlogic/internal/utils"
)

// UITester performs browser-based UI testing.
// It works in two modes:
//  1. Headless HTTP mode (always available): fetches the page, checks status, title, content, screenshots via external tools
//  2. Playwright mode (when npx playwright is available): runs Playwright test scripts for full interaction testing
type UITester struct {
	BaseAgent
}

// NewUITester creates the UI testing agent.
func NewUITester(eventBus *core.EventBus, deps *Deps) *UITester {
	return &UITester{
		BaseAgent: NewBaseAgent("UITester", "Browser-based UI testing: page loads, element checks, screenshot capture, Playwright scripts",
			[]string{"page_load", "element_check", "screenshot", "playwright_test", "accessibility_check", "mfa_login", "mfa_sessions"},
			eventBus, deps),
	}
}

// Execute runs a UI test task.
func (u *UITester) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	u.setStatus(core.AgentStatusRunning)
	defer u.setStatus(core.AgentStatusIdle)

	action := "page_load"
	if a, ok := job.Params["action"].(string); ok && a != "" {
		action = a
	}

	switch action {
	case "page_load":
		return u.pageLoad(ctx, job)
	case "element_check":
		return u.elementCheck(ctx, job)
	case "screenshot":
		return u.screenshot(ctx, job)
	case "playwright_test":
		return u.playwrightTest(ctx, job)
	case "accessibility_check":
		return u.accessibilityCheck(ctx, job)
	case "mfa_login":
		return u.mfaLogin(ctx, job)
	case "mfa_sessions":
		return u.listMFASessions(ctx, job)
	default:
		return u.pageLoad(ctx, job)
	}
}

// pageLoad fetches a URL, verifies it loads, checks title/content/status.
func (u *UITester) pageLoad(ctx context.Context, job *core.Job) (*core.Result, error) {
	url, _ := job.Params["url"].(string)
	if url == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url parameter is required", Data: map[string]interface{}{}}, nil
	}

	expectTitle, _ := job.Params["expect_title"].(string)
	expectContent, _ := job.Params["expect_content"].(string)

	// Resolve SSO/auth if configured
	auth, authErr := resolveTestAuth(ctx, u.deps, job.Params)
	if authErr != nil {
		u.emitProgress(ctx, 0.1, "SSO auth failed: "+authErr.Error())
	}

	u.emitProgress(ctx, 0.2, "Loading page: "+url)

	client := security.ProxiedHTTPClient()
	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("invalid URL: %v", err), Data: map[string]interface{}{}}, nil
	}
	req.Header.Set("User-Agent", "SquadLogic-UITester/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	applyAuthToRequest(req, auth)

	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("page load failed: %v", err),
			Data:   map[string]interface{}{"url": url, "latency_ms": latency},
		}, nil
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024)) // 512KB max
	body := string(bodyBytes)

	u.emitProgress(ctx, 0.6, "Analyzing page response")

	checks := []map[string]interface{}{}
	allPassed := true

	// Status check
	statusOK := resp.StatusCode >= 200 && resp.StatusCode < 400
	checks = append(checks, map[string]interface{}{
		"check": "status_code", "expected": "2xx/3xx", "actual": resp.StatusCode, "passed": statusOK,
	})
	if !statusOK {
		allPassed = false
	}

	// Content-Type check
	ct := resp.Header.Get("Content-Type")
	isHTML := strings.Contains(ct, "text/html")
	checks = append(checks, map[string]interface{}{
		"check": "content_type", "expected": "text/html", "actual": ct, "passed": isHTML,
	})

	// Title check
	title := extractTitle(body)
	if expectTitle != "" {
		titleMatch := strings.Contains(strings.ToLower(title), strings.ToLower(expectTitle))
		checks = append(checks, map[string]interface{}{
			"check": "title", "expected": expectTitle, "actual": title, "passed": titleMatch,
		})
		if !titleMatch {
			allPassed = false
		}
	} else if title != "" {
		checks = append(checks, map[string]interface{}{
			"check": "title", "actual": title, "passed": true,
		})
	}

	// Content check
	if expectContent != "" {
		found := strings.Contains(body, expectContent)
		checks = append(checks, map[string]interface{}{
			"check": "content_contains", "expected": expectContent, "passed": found,
		})
		if !found {
			allPassed = false
		}
	}

	// Page size
	checks = append(checks, map[string]interface{}{
		"check": "page_size_bytes", "actual": len(bodyBytes), "passed": len(bodyBytes) > 0,
	})

	// Performance thresholds
	slowLoad := latency > 3000
	checks = append(checks, map[string]interface{}{
		"check": "load_time", "actual_ms": latency, "threshold_ms": 3000, "passed": !slowLoad,
	})

	status := core.AgentStatusSuccess
	if !allPassed {
		status = core.AgentStatusFailed
	}

	data := map[string]interface{}{
		"url":          url,
		"status_code":  resp.StatusCode,
		"latency_ms":   latency,
		"title":        title,
		"content_type": ct,
		"page_size":    len(bodyBytes),
		"checks":       checks,
		"all_passed":   allPassed,
		"next_agent":   "SecurityScanner",
	}

	// LLM analysis
	if u.deps.LLM != nil && u.deps.LLM.Available() {
		u.emitProgress(ctx, 0.8, "AI analyzing page")
		checksJSON, _ := json.Marshal(checks)
		analysis, err := u.deps.LLM.Complete(ctx,
			"You are a QA engineer analyzing UI test results. Summarize findings and suggest next steps.",
			fmt.Sprintf("URL: %s\nStatus: %d\nLatency: %dms\nTitle: %s\nChecks: %s", url, resp.StatusCode, latency, title, string(checksJSON)),
		)
		if err == nil {
			data["ai_analysis"] = analysis
		}
	}

	return &core.Result{ID: uuid.New().String(), Status: status, Data: data}, nil
}

// elementCheck checks for specific HTML elements/text in the page.
func (u *UITester) elementCheck(ctx context.Context, job *core.Job) (*core.Result, error) {
	url, _ := job.Params["url"].(string)
	if url == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url parameter is required", Data: map[string]interface{}{}}, nil
	}

	// Elements to check: array of {selector_text, required}
	elementsRaw, _ := job.Params["elements"].([]interface{})
	if len(elementsRaw) == 0 {
		// Also accept a single search text
		if search, ok := job.Params["search_text"].(string); ok && search != "" {
			elementsRaw = []interface{}{map[string]interface{}{"text": search, "required": true}}
		}
	}

	// Resolve SSO/auth if configured
	auth, _ := resolveTestAuth(ctx, u.deps, job.Params)

	u.emitProgress(ctx, 0.2, "Loading page for element check")

	client := security.ProxiedHTTPClient()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: map[string]interface{}{}}, nil
	}
	req.Header.Set("User-Agent", "SquadLogic-UITester/1.0")
	applyAuthToRequest(req, auth)

	resp, err := client.Do(req)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: map[string]interface{}{}}, nil
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	body := string(bodyBytes)

	checks := []map[string]interface{}{}
	allPassed := true

	for _, elem := range elementsRaw {
		e, ok := elem.(map[string]interface{})
		if !ok {
			continue
		}
		text, _ := e["text"].(string)
		required := true
		if r, ok := e["required"].(bool); ok {
			required = r
		}

		found := strings.Contains(body, text)
		passed := found || !required
		if !passed {
			allPassed = false
		}
		checks = append(checks, map[string]interface{}{
			"element": text, "found": found, "required": required, "passed": passed,
		})
	}

	status := core.AgentStatusSuccess
	if !allPassed {
		status = core.AgentStatusFailed
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: status,
		Data: map[string]interface{}{
			"url":        url,
			"checks":     checks,
			"all_passed": allPassed,
			"next_agent": "SecurityScanner",
		},
	}, nil
}

// screenshot uses external tools to capture a screenshot if available.
func (u *UITester) screenshot(ctx context.Context, job *core.Job) (*core.Result, error) {
	url, _ := job.Params["url"].(string)
	if url == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url parameter is required", Data: map[string]interface{}{}}, nil
	}

	// Resolve SSO/auth for browser injection
	auth, _ := resolveTestAuth(ctx, u.deps, job.Params)
	authSetup := generatePlaywrightAuthSetup(auth, url)

	// Try Playwright screenshot (auto-install if needed)
	if ensurePlaywright() {
		outFile := fmt.Sprintf("/tmp/squadlogic_screenshot_%s.png", uuid.New().String()[:8])
		authSnippet := ""
		if authSetup != "" {
			authSnippet = "\n" + authSetup
		}
		script := fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const browser = await chromium.launch();
  const context = await browser.newContext();
  const page = await context.newPage();%s
  await page.goto('%s', {waitUntil: 'networkidle', timeout: 30000});
  await page.screenshot({path: '%s', fullPage: true});
  await browser.close();
  console.log(JSON.stringify({success: true, file: '%s'}));
})();`, authSnippet, url, outFile, outFile)

		cmd := exec.CommandContext(ctx, "node", "-e", script)
		utils.HideWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err == nil {
			return &core.Result{
				ID:     uuid.New().String(),
				Status: core.AgentStatusSuccess,
				Data: map[string]interface{}{
					"url":            url,
					"screenshot_path": outFile,
					"method":         "playwright",
					"output":         string(out),
				},
				Artifacts: []core.Artifact{{
					ID:       uuid.New().String(),
					Name:     "screenshot.png",
					Type:     "screenshot",
					Path:     outFile,
					MimeType: "image/png",
				}},
			}, nil
		}
		// Fall through to headless capture
	}

	// Fallback: just load the page and report metadata
	return u.pageLoad(ctx, job)
}

// playwrightTest runs a Playwright test script provided by the user.
func (u *UITester) playwrightTest(ctx context.Context, job *core.Job) (*core.Result, error) {
	script, _ := job.Params["script"].(string)
	url, _ := job.Params["url"].(string)

	if script == "" && url == "" {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "Either 'script' (Playwright JS) or 'url' parameter is required",
			Data:   map[string]interface{}{},
		}, nil
	}

	if !ensurePlaywright() {
		// Fallback to HTTP-based testing
		if url != "" {
			job.Params["action"] = "page_load"
			return u.pageLoad(ctx, job)
		}
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "Playwright not available. Install with: npm install playwright && npx playwright install chromium",
			Data:   map[string]interface{}{"playwright_available": false},
		}, nil
	}

	// Resolve SSO/auth for Playwright browser injection
	auth, authErr := resolveTestAuth(ctx, u.deps, job.Params)
	if authErr != nil {
		u.emitProgress(ctx, 0.2, "SSO auth failed: "+authErr.Error())
	}

	// If MFA interactive is needed and no saved session, redirect to mfa_login first
	if auth != nil && auth.UseMFASession {
		u.emitProgress(ctx, 0.2, "MFA required — launching headed browser for interactive login")
		mfaResult, mfaErr := u.mfaLogin(ctx, job)
		if mfaErr != nil || mfaResult.Status == core.AgentStatusFailed {
			errMsg := "MFA login failed"
			if mfaErr != nil {
				errMsg = mfaErr.Error()
			} else if mfaResult.Error != "" {
				errMsg = mfaResult.Error
			}
			return &core.Result{
				ID:     uuid.New().String(),
				Status: core.AgentStatusFailed,
				Error:  errMsg,
				Data:   map[string]interface{}{"mfa_required": true},
			}, nil
		}
		// MFA succeeded — re-resolve auth (should now find saved session)
		auth, _ = resolveTestAuth(ctx, u.deps, job.Params)
	}

	// Determine browser mode: headed vs headless
	browserMode, _ := job.Params["browser_mode"].(string)
	headless := browserMode != "headed"

	// If only URL given, generate a default test script
	if script == "" && url != "" {
		expectTitle, _ := job.Params["expect_title"].(string)
		expectContent, _ := job.Params["expect_content"].(string)
		script = generateMFAAwarePlaywrightScript(url, expectTitle, expectContent, auth, headless)
	} else if auth != nil {
		// Inject auth setup into user-provided scripts
		authSetup := generatePlaywrightAuthSetup(auth, url)
		if authSetup != "" {
			if idx := strings.Index(script, "page.goto"); idx > 0 {
				script = script[:idx] + authSetup + "\n    " + script[idx:]
			}
		}
		// If MFA session, wrap the script to load storageState
		if auth.TokenInjection == "mfa_session" && auth.MFAStorageStatePath != "" && !auth.UseMFASession {
			script = wrapScriptWithStorageState(script, auth.MFAStorageStatePath, headless)
		}
	}

	u.emitProgress(ctx, 0.3, "Running Playwright test")

	cmd := exec.CommandContext(ctx, "node", "-e", script)
	utils.HideWindow(cmd)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	latency := time.Since(start).Milliseconds()

	output := string(out)

	if err != nil {
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Playwright test failed: %v", err),
			Data: map[string]interface{}{
				"output":     output,
				"latency_ms": latency,
				"method":     "playwright",
			},
		}, nil
	}

	// Try to parse structured output
	var testOutput map[string]interface{}
	if jErr := json.Unmarshal(out, &testOutput); jErr != nil {
		testOutput = map[string]interface{}{"raw_output": output}
	}
	testOutput["latency_ms"] = latency
	testOutput["method"] = "playwright"

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   testOutput,
	}, nil
}

// accessibilityCheck performs basic accessibility checks on a page.
func (u *UITester) accessibilityCheck(ctx context.Context, job *core.Job) (*core.Result, error) {
	url, _ := job.Params["url"].(string)
	if url == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "url parameter is required", Data: map[string]interface{}{}}, nil
	}

	// Resolve SSO/auth if configured
	auth, _ := resolveTestAuth(ctx, u.deps, job.Params)

	client := security.ProxiedHTTPClient()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: map[string]interface{}{}}, nil
	}
	req.Header.Set("User-Agent", "SquadLogic-UITester/1.0")
	applyAuthToRequest(req, auth)

	resp, err := client.Do(req)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: map[string]interface{}{}}, nil
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	body := string(bodyBytes)
	bodyLower := strings.ToLower(body)

	findings := []map[string]interface{}{}

	// Check for lang attribute
	hasLang := strings.Contains(bodyLower, "<html") && strings.Contains(bodyLower, "lang=")
	findings = append(findings, map[string]interface{}{
		"check": "html_lang_attribute", "passed": hasLang, "severity": "warning",
		"detail": "The <html> element should have a lang attribute for screen readers.",
	})

	// Check for alt attributes on images
	imgCount := strings.Count(bodyLower, "<img")
	altCount := strings.Count(bodyLower, "alt=")
	missingAlt := imgCount - altCount
	if missingAlt < 0 {
		missingAlt = 0
	}
	findings = append(findings, map[string]interface{}{
		"check": "img_alt_attributes", "total_images": imgCount, "missing_alt": missingAlt,
		"passed": missingAlt == 0, "severity": "error",
		"detail": "All images must have alt attributes for accessibility.",
	})

	// Check for heading hierarchy (h1 exists)
	hasH1 := strings.Contains(bodyLower, "<h1")
	findings = append(findings, map[string]interface{}{
		"check": "heading_h1", "passed": hasH1, "severity": "warning",
		"detail": "Page should have at least one <h1> heading.",
	})

	// Check viewport meta
	hasViewport := strings.Contains(bodyLower, "name=\"viewport\"") || strings.Contains(bodyLower, "name='viewport'")
	findings = append(findings, map[string]interface{}{
		"check": "viewport_meta", "passed": hasViewport, "severity": "warning",
		"detail": "Page should have a viewport meta tag for mobile accessibility.",
	})

	// Check for skip navigation link
	hasSkipNav := strings.Contains(bodyLower, "skip") && (strings.Contains(bodyLower, "nav") || strings.Contains(bodyLower, "content"))
	findings = append(findings, map[string]interface{}{
		"check": "skip_navigation", "passed": hasSkipNav, "severity": "info",
		"detail": "Consider adding a skip-to-content link for keyboard users.",
	})

	allPassed := true
	for _, f := range findings {
		if !f["passed"].(bool) && f["severity"] == "error" {
			allPassed = false
		}
	}

	status := core.AgentStatusSuccess
	if !allPassed {
		status = core.AgentStatusFailed
	}

	data := map[string]interface{}{
		"url":        url,
		"findings":   findings,
		"all_passed": allPassed,
	}

	if u.deps.LLM != nil && u.deps.LLM.Available() {
		findingsJSON, _ := json.Marshal(findings)
		analysis, err := u.deps.LLM.Complete(ctx,
			"You are a web accessibility expert. Analyze these findings and suggest remediation steps following WCAG 2.1 guidelines.",
			fmt.Sprintf("URL: %s\nFindings: %s", url, string(findingsJSON)),
		)
		if err == nil {
			data["ai_analysis"] = analysis
		}
	}

	return &core.Result{ID: uuid.New().String(), Status: status, Data: data}, nil
}

// --- helpers ---

func extractTitle(html string) string {
	lower := strings.ToLower(html)
	start := strings.Index(lower, "<title>")
	if start == -1 {
		start = strings.Index(lower, "<title ")
	}
	if start == -1 {
		return ""
	}
	// Find the closing >
	gt := strings.Index(html[start:], ">")
	if gt == -1 {
		return ""
	}
	start += gt + 1
	end := strings.Index(lower[start:], "</title>")
	if end == -1 {
		return ""
	}
	return strings.TrimSpace(html[start : start+end])
}

func playwrightAvailable() bool {
	_, err := exec.LookPath("node")
	if err != nil {
		return false
	}
	// Verify the playwright npm module is actually requireable by Node
	cmd := exec.Command("node", "-e", "require('playwright')")
	utils.HideWindow(cmd)
	return cmd.Run() == nil
}

// ensurePlaywright checks if playwright is installed and installs it if not.
// Returns true if playwright is available after the check.
func ensurePlaywright() bool {
	if playwrightAvailable() {
		return true
	}
	// Try to install playwright + browsers
	install := exec.Command("npm", "install", "playwright")
	utils.HideWindow(install)
	if err := install.Run(); err != nil {
		return false
	}
	// Install browser binaries
	browsers := exec.Command("npx", "playwright", "install", "chromium")
	utils.HideWindow(browsers)
	browsers.Run() // best-effort
	return playwrightAvailable()
}

func generatePlaywrightScript(url, expectTitle, expectContent string) string {
	return generateAuthPlaywrightScript(url, expectTitle, expectContent, nil)
}

func generateAuthPlaywrightScript(url, expectTitle, expectContent string, auth *testAuthResult) string {
	checks := []string{}
	if expectTitle != "" {
		checks = append(checks, fmt.Sprintf(`
    const title = await page.title();
    results.title = title;
    results.title_match = title.toLowerCase().includes(%q);`, strings.ToLower(expectTitle)))
	}
	if expectContent != "" {
		checks = append(checks, fmt.Sprintf(`
    const content = await page.content();
    results.content_found = content.includes(%q);`, expectContent))
	}

	authSetup := ""
	if auth != nil {
		authSetup = generatePlaywrightAuthSetup(auth, url)
		if authSetup != "" {
			authSetup = "\n" + authSetup
		}
	}

	return fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const results = {};
  try {
    const browser = await chromium.launch();
    const context = await browser.newContext();
    const page = await context.newPage();%s
    const start = Date.now();
    const response = await page.goto('%s', {waitUntil: 'networkidle', timeout: 30000});
    results.load_time_ms = Date.now() - start;
    results.status_code = response.status();
    results.url = page.url();
    results.title = await page.title();
    results.auth_strategy = %q;
    %s
    await browser.close();
    results.success = true;
  } catch(e) {
    results.success = false;
    results.error = e.message;
  }
  console.log(JSON.stringify(results));
})();`, authSetup, url, authStrategyLabel(auth), strings.Join(checks, "\n"))
}

func authStrategyLabel(auth *testAuthResult) string {
	if auth == nil {
		return "none"
	}
	return auth.TokenInjection
}

// mfaLogin launches a headed (visible) browser for the user to complete MFA interactively.
// After login succeeds (detected by URL pattern), the browser state is saved for reuse.
func (u *UITester) mfaLogin(ctx context.Context, job *core.Job) (*core.Result, error) {
	if !ensurePlaywright() {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "Playwright not available. Install with: npm install playwright && npx playwright install chromium",
			Data:   map[string]interface{}{"playwright_available": false},
		}, nil
	}

	loginURL, _ := job.Params["mfa_login_url"].(string)
	if loginURL == "" {
		loginURL, _ = job.Params["url"].(string)
	}
	if loginURL == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "mfa_login_url or url is required", Data: map[string]interface{}{}}, nil
	}

	domain := extractDomainFromURL(loginURL)
	provider, _ := job.Params["auth_provider"].(string)
	mfaType, _ := job.Params["mfa_type"].(string)
	username, _ := job.Params["username"].(string)
	successPattern, _ := job.Params["mfa_success_pattern"].(string)

	timeoutSec := 120
	if t, ok := job.Params["mfa_timeout_sec"].(float64); ok && t > 0 {
		timeoutSec = int(t)
	}

	sessionTTLHours := 8.0
	if t, ok := job.Params["mfa_session_ttl_hours"].(float64); ok && t > 0 {
		sessionTTLHours = t
	}

	storagePath, err := mfaStorageStatePath(domain, provider)
	if err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: map[string]interface{}{}}, nil
	}

	u.emitProgress(ctx, 0.1, fmt.Sprintf("Opening browser for MFA login at %s — complete authentication within %ds", domain, timeoutSec))

	// Build the MFA login script — launches HEADED browser, waits for user to complete MFA
	waitCondition := fmt.Sprintf(`
      // Wait for MFA to complete — poll for URL change or page content change
      const maxWait = %d * 1000;
      const start = Date.now();
      let mfaCompleted = false;

      while (Date.now() - start < maxWait) {
        const currentURL = page.url();`, timeoutSec)

	if successPattern != "" {
		waitCondition += fmt.Sprintf(`
        if (currentURL.includes(%q)) {
          mfaCompleted = true;
          break;
        }`, successPattern)
	} else {
		// No explicit success pattern — detect when we leave the login/MFA page
		waitCondition += fmt.Sprintf(`
        // Check if we've moved past the login domain or MFA patterns disappeared
        const content = await page.content();
        const lower = content.toLowerCase();
        const onMFAPage = %s;
        const onLoginPage = lower.includes('sign in') || lower.includes('log in') || lower.includes('password');
        if (!onMFAPage && !onLoginPage && currentURL !== %q) {
          mfaCompleted = true;
          break;
        }`, mfaDetectionJS(), loginURL)
	}

	waitCondition += `
        await page.waitForTimeout(2000);
      }`

	script := fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const results = {};
  try {
    const browser = await chromium.launch({ headless: false });
    const context = await browser.newContext();
    const page = await context.newPage();

    console.error('Navigating to login page...');
    await page.goto(%q, { waitUntil: 'domcontentloaded', timeout: 30000 });

    console.error('Waiting for MFA completion — please complete authentication in the browser window...');
    %s

    if (mfaCompleted) {
      // Save browser state (cookies + localStorage) for future test runs
      await context.storageState({ path: %q });
      results.success = true;
      results.final_url = page.url();
      results.storage_state_path = %q;
      results.message = 'MFA login completed successfully — session saved';
      console.error('MFA completed! Session saved.');
    } else {
      results.success = false;
      results.error = 'MFA timeout — authentication was not completed within ' + %d + ' seconds';
      results.final_url = page.url();
      console.error('MFA timed out.');
    }

    await browser.close();
  } catch(e) {
    results.success = false;
    results.error = e.message;
  }
  console.log(JSON.stringify(results));
})();`, loginURL, waitCondition, storagePath, storagePath, timeoutSec)

	u.emitProgress(ctx, 0.2, "Headed browser launched — waiting for MFA completion...")

	cmd := exec.CommandContext(ctx, "node", "-e", script)
	utils.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	output := string(out)

	if err != nil {
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("MFA login browser failed: %v — %s", err, output),
			Data:   map[string]interface{}{"output": output},
		}, nil
	}

	// Parse the result
	var result map[string]interface{}
	if jErr := json.Unmarshal(out, &result); jErr != nil {
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusFailed,
			Error:  "Failed to parse MFA login result",
			Data:   map[string]interface{}{"raw_output": output},
		}, nil
	}

	success, _ := result["success"].(bool)
	if !success {
		errMsg, _ := result["error"].(string)
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusFailed,
			Error:  errMsg,
			Data:   result,
		}, nil
	}

	// Save the MFA session metadata
	session := &MFASession{
		Domain:           domain,
		AuthProvider:     provider,
		CapturedAt:       time.Now(),
		ExpiresAt:        time.Now().Add(time.Duration(sessionTTLHours * float64(time.Hour))),
		StorageStatePath: storagePath,
		MFAType:          mfaType,
		Username:         username,
	}
	if saveErr := SaveMFASession(session); saveErr != nil {
		u.emitProgress(ctx, 0.9, "Warning: MFA login succeeded but session save failed: "+saveErr.Error())
	}

	u.emitProgress(ctx, 1.0, "MFA login completed — session saved for reuse")

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   result,
	}, nil
}

// listMFASessions returns all active MFA sessions.
func (u *UITester) listMFASessions(ctx context.Context, job *core.Job) (*core.Result, error) {
	sessions, err := ListMFASessions()
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("Failed to list MFA sessions: %v", err),
			Data:   map[string]interface{}{},
		}, nil
	}

	sessionList := []map[string]interface{}{}
	for _, s := range sessions {
		sessionList = append(sessionList, map[string]interface{}{
			"domain":        s.Domain,
			"auth_provider": s.AuthProvider,
			"mfa_type":      s.MFAType,
			"username":      s.Username,
			"captured_at":   s.CapturedAt.Format(time.RFC3339),
			"expires_at":    s.ExpiresAt.Format(time.RFC3339),
			"remaining_min": int(time.Until(s.ExpiresAt).Minutes()),
		})
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"sessions": sessionList,
			"count":    len(sessionList),
		},
	}, nil
}

// generateMFAAwarePlaywrightScript creates a Playwright test script that handles MFA sessions.
func generateMFAAwarePlaywrightScript(url, expectTitle, expectContent string, auth *testAuthResult, headless bool) string {
	checks := []string{}
	if expectTitle != "" {
		checks = append(checks, fmt.Sprintf(`
    const title = await page.title();
    results.title = title;
    results.title_match = title.toLowerCase().includes(%q);`, strings.ToLower(expectTitle)))
	}
	if expectContent != "" {
		checks = append(checks, fmt.Sprintf(`
    const content = await page.content();
    results.content_found = content.includes(%q);`, expectContent))
	}

	headlessStr := "true"
	if !headless {
		headlessStr = "false"
	}

	// Determine if we should load a saved MFA storage state
	contextSetup := "await browser.newContext()"
	if auth != nil && auth.TokenInjection == "mfa_session" && auth.MFAStorageStatePath != "" && !auth.UseMFASession {
		contextSetup = fmt.Sprintf(`await browser.newContext({ storageState: %q })`, auth.MFAStorageStatePath)
	}

	authSetup := ""
	if auth != nil && auth.TokenInjection != "mfa_session" {
		authSetup = generatePlaywrightAuthSetup(auth, url)
		if authSetup != "" {
			authSetup = "\n" + authSetup
		}
	}

	// Add MFA detection — if test hits an MFA page, report it
	mfaDetection := `
    // Check if we landed on an MFA page
    const pageContent = await page.content();
    const pageLower = pageContent.toLowerCase();` + fmt.Sprintf(`
    const hitMFA = %s;`, mfaDetectionJS()) + `
    if (hitMFA) {
      results.mfa_detected = true;
      results.mfa_message = 'Page requires MFA — use auth_strategy: mfa_interactive to complete login first';
    }`

	return fmt.Sprintf(`
const { chromium } = require('playwright');
(async () => {
  const results = {};
  try {
    const browser = await chromium.launch({ headless: %s });
    const context = %s;
    const page = await context.newPage();%s
    const start = Date.now();
    const response = await page.goto(%q, {waitUntil: 'networkidle', timeout: 30000});
    results.load_time_ms = Date.now() - start;
    results.status_code = response.status();
    results.url = page.url();
    results.title = await page.title();
    results.auth_strategy = %q;
    %s
    %s
    await browser.close();
    results.success = true;
  } catch(e) {
    results.success = false;
    results.error = e.message;
  }
  console.log(JSON.stringify(results));
})();`, headlessStr, contextSetup, authSetup, url, authStrategyLabel(auth),
		mfaDetection, strings.Join(checks, "\n"))
}

// wrapScriptWithStorageState modifies a Playwright script to load an MFA session storage state.
func wrapScriptWithStorageState(script string, storagePath string, headless bool) string {
	headlessStr := "true"
	if !headless {
		headlessStr = "false"
	}

	// Replace chromium.launch() with headless option
	script = strings.Replace(script, "chromium.launch()", fmt.Sprintf("chromium.launch({ headless: %s })", headlessStr), 1)
	script = strings.Replace(script, "chromium.launch({})","chromium.launch({ headless: "+headlessStr+" })", 1)

	// Replace browser.newContext() with storageState
	script = strings.Replace(script,
		"browser.newContext()",
		fmt.Sprintf(`browser.newContext({ storageState: %q })`, storagePath),
		1)

	return script
}

// mfaDetectionJS returns a JS expression that checks if the page content has MFA indicators.
func mfaDetectionJS() string {
	conditions := []string{}
	for _, p := range mfaPagePatterns {
		conditions = append(conditions, fmt.Sprintf(`pageLower.includes(%q)`, p))
	}
	return strings.Join(conditions, " || ")
}

