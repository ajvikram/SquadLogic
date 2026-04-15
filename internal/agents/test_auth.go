package agents

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/squadlogic/squadlogic/internal/security"
)

// testAuthResult holds the result of resolving SSO/auth for a test.
type testAuthResult struct {
	// Headers to inject into HTTP requests (e.g. "Authorization: Bearer <token>")
	Headers map[string]string
	// Cookies to inject (name → value), used for both HTTP and Playwright cookie injection
	Cookies map[string]string
	// AccessToken is the raw OIDC token for Playwright localStorage injection
	AccessToken string
	// TokenInjection indicates how to inject the token: "header", "cookie", "storage"
	TokenInjection string
	// CookieDomain for Playwright cookie injection
	CookieDomain string
	// MFA-related fields
	// UseMFASession indicates this auth requires a headed browser with MFA
	UseMFASession bool
	// MFAStorageStatePath is the path to a Playwright storageState JSON from a prior MFA session
	MFAStorageStatePath string
	// MFALoginURL is the login page URL to navigate to for interactive MFA
	MFALoginURL string
	// MFASuccessPattern is a URL substring that indicates login completed (e.g. "/dashboard", "/home")
	MFASuccessPattern string
	// MFATimeoutSec is how long to wait for the user to complete MFA (default 120s)
	MFATimeoutSec int
	// MFAType is the expected MFA method (totp, push, rsa, sms) — informational
	MFAType string
}

// resolveTestAuth acquires an auth token/credential based on the test's auth strategy.
// It returns headers, cookies, or a token for injection into the test execution.
func resolveTestAuth(ctx context.Context, deps *Deps, params map[string]interface{}) (*testAuthResult, error) {
	strategy, _ := params["auth_strategy"].(string)
	if strategy == "" || strategy == "none" {
		return nil, nil // no auth needed
	}

	result := &testAuthResult{
		Headers: map[string]string{},
		Cookies: map[string]string{},
	}

	injection, _ := params["token_injection"].(string)
	if injection == "" {
		injection = "header"
	}
	result.TokenInjection = injection

	if domain, ok := params["cookie_domain"].(string); ok {
		result.CookieDomain = domain
	}

	switch strategy {
	case "oidc":
		return resolveOIDC(ctx, deps, params, result)
	case "basic":
		return resolveBasicAuth(deps, params, result)
	case "bearer":
		return resolveBearerToken(deps, params, result)
	case "cookie":
		return resolveStaticCookie(params, result)
	case "mfa_interactive":
		return resolveMFAInteractive(params, result)
	default:
		return nil, fmt.Errorf("unknown auth strategy: %s", strategy)
	}
}

// resolveOIDC uses the configured OIDC provider to get a token via client credentials.
func resolveOIDC(ctx context.Context, deps *Deps, params map[string]interface{}, result *testAuthResult) (*testAuthResult, error) {
	if deps.AuthMW == nil {
		return nil, fmt.Errorf("OIDC auth requested but AuthMiddleware not configured")
	}

	provider, _ := params["auth_provider"].(string)
	scope, _ := params["auth_scopes"].(string)
	if scope == "" {
		scope = "openid"
	}

	// Use AuthMiddleware to get a token via a dummy request
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://placeholder", nil)
	cfg := &security.AuthRequestConfig{
		Method:   security.AuthMethodOIDC,
		Provider: provider,
		Scope:    scope,
	}

	if err := deps.AuthMW.Apply(req, cfg); err != nil {
		return nil, fmt.Errorf("OIDC token acquisition failed: %w", err)
	}

	// Extract the token from the applied header
	authHeader := req.Header.Get("Authorization")
	if authHeader == "" {
		return nil, fmt.Errorf("OIDC provider returned no token")
	}

	token := strings.TrimPrefix(authHeader, "Bearer ")
	result.AccessToken = token

	switch result.TokenInjection {
	case "header":
		result.Headers["Authorization"] = authHeader
	case "cookie":
		cookieName, _ := params["cookie_name"].(string)
		if cookieName == "" {
			cookieName = "access_token"
		}
		result.Cookies[cookieName] = token
	case "storage":
		// Token stored in result.AccessToken for Playwright localStorage injection
	}

	return result, nil
}

// resolveBasicAuth gets username:password from the vault.
func resolveBasicAuth(deps *Deps, params map[string]interface{}, result *testAuthResult) (*testAuthResult, error) {
	credRef, _ := params["credential_ref"].(string)
	if credRef == "" {
		return nil, fmt.Errorf("basic auth requires credential_ref")
	}
	if deps.CredStore == nil {
		return nil, fmt.Errorf("basic auth requested but CredentialStore not configured")
	}

	value, err := deps.CredStore.Get(credRef, "test_auth")
	if err != nil {
		return nil, fmt.Errorf("credential lookup failed: %w", err)
	}

	encoded := base64.StdEncoding.EncodeToString(value)
	result.Headers["Authorization"] = "Basic " + encoded
	return result, nil
}

// resolveBearerToken gets a stored token from the vault.
func resolveBearerToken(deps *Deps, params map[string]interface{}, result *testAuthResult) (*testAuthResult, error) {
	credRef, _ := params["credential_ref"].(string)
	if credRef == "" {
		return nil, fmt.Errorf("bearer token auth requires credential_ref")
	}
	if deps.CredStore == nil {
		return nil, fmt.Errorf("bearer auth requested but CredentialStore not configured")
	}

	value, err := deps.CredStore.Get(credRef, "test_auth")
	if err != nil {
		return nil, fmt.Errorf("credential lookup failed: %w", err)
	}

	token := string(value)
	result.AccessToken = token

	switch result.TokenInjection {
	case "header":
		result.Headers["Authorization"] = "Bearer " + token
	case "cookie":
		cookieName, _ := params["cookie_name"].(string)
		if cookieName == "" {
			cookieName = "access_token"
		}
		result.Cookies[cookieName] = token
	case "storage":
		// Token stored in result.AccessToken for Playwright
	}

	return result, nil
}

// resolveStaticCookie injects a pre-known cookie (e.g. from a prior login session).
func resolveStaticCookie(params map[string]interface{}, result *testAuthResult) (*testAuthResult, error) {
	cookieName, _ := params["cookie_name"].(string)
	cookieValue, _ := params["cookie_value"].(string)
	if cookieName == "" || cookieValue == "" {
		return nil, fmt.Errorf("cookie auth requires cookie_name and cookie_value")
	}
	result.Cookies[cookieName] = cookieValue
	result.TokenInjection = "cookie"
	return result, nil
}

// applyAuthToRequest injects resolved auth credentials into an HTTP request.
func applyAuthToRequest(req *http.Request, auth *testAuthResult) {
	if auth == nil {
		return
	}
	for k, v := range auth.Headers {
		req.Header.Set(k, v)
	}
	for name, value := range auth.Cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
}

// generatePlaywrightAuthSetup generates JS code to inject auth state into a Playwright browser context.
func generatePlaywrightAuthSetup(auth *testAuthResult, url string) string {
	if auth == nil {
		return ""
	}

	var lines []string

	switch auth.TokenInjection {
	case "cookie":
		for name, value := range auth.Cookies {
			domain := auth.CookieDomain
			if domain == "" {
				domain = extractDomainFromURL(url)
			}
			lines = append(lines, fmt.Sprintf(
				`    await context.addCookies([{name: %q, value: %q, domain: %q, path: '/'}]);`,
				name, value, domain))
		}
	case "storage":
		if auth.AccessToken != "" {
			lines = append(lines, fmt.Sprintf(
				`    await page.evaluate(() => { localStorage.setItem('access_token', %q); });`,
				auth.AccessToken))
		}
	case "header":
		for k, v := range auth.Headers {
			lines = append(lines, fmt.Sprintf(
				`    await page.route('**/*', (route, request) => { route.continue({ headers: { ...request.headers(), %q: %q } }); });`,
				k, v))
		}
	case "mfa_session":
		// Load Playwright storage state from a prior MFA session
		if auth.MFAStorageStatePath != "" && !auth.UseMFASession {
			// MFA session already exists — inject via storageState on context creation
			// This is handled at the browser launch level, not here
			lines = append(lines, fmt.Sprintf(
				`    // MFA session loaded from: %s`, auth.MFAStorageStatePath))
		}
	}

	return strings.Join(lines, "\n")
}

// extractDomainFromURL extracts the domain from a URL string.
func extractDomainFromURL(rawURL string) string {
	// Remove protocol
	s := rawURL
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	// Remove path
	if idx := strings.Index(s, "/"); idx >= 0 {
		s = s[:idx]
	}
	// Remove port
	if idx := strings.Index(s, ":"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

// resolveMFAInteractive sets up MFA-based auth. It checks for a saved session first;
// if none exists or it's expired, it flags that a headed browser launch is needed.
func resolveMFAInteractive(params map[string]interface{}, result *testAuthResult) (*testAuthResult, error) {
	loginURL, _ := params["mfa_login_url"].(string)
	if loginURL == "" {
		// Fall back to the test URL itself
		loginURL, _ = params["url"].(string)
	}
	if loginURL == "" {
		return nil, fmt.Errorf("mfa_interactive requires mfa_login_url or url parameter")
	}

	domain := extractDomainFromURL(loginURL)
	provider, _ := params["auth_provider"].(string)
	mfaType, _ := params["mfa_type"].(string)
	successPattern, _ := params["mfa_success_pattern"].(string)

	timeoutSec := 120
	if t, ok := params["mfa_timeout_sec"].(float64); ok && t > 0 {
		timeoutSec = int(t)
	}

	result.MFALoginURL = loginURL
	result.MFASuccessPattern = successPattern
	result.MFATimeoutSec = timeoutSec
	result.MFAType = mfaType
	result.CookieDomain = domain

	// Check for a saved session
	saved := LoadMFASession(domain, provider)
	if saved != nil {
		// Reuse saved session — no headed browser needed
		result.UseMFASession = false
		result.MFAStorageStatePath = saved.StorageStatePath
		result.TokenInjection = "mfa_session"
		return result, nil
	}

	// No saved session — need headed browser for MFA
	result.UseMFASession = true
	storagePath, err := mfaStorageStatePath(domain, provider)
	if err != nil {
		return nil, fmt.Errorf("cannot determine MFA storage path: %w", err)
	}
	result.MFAStorageStatePath = storagePath
	result.TokenInjection = "mfa_session"

	return result, nil
}

