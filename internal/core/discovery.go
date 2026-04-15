package core

import "time"

// DiscoveryType categorizes what kind of discovery was performed.
type DiscoveryType string

const (
	DiscoveryUI  DiscoveryType = "ui"
	DiscoveryAPI DiscoveryType = "api"
)

// Discovery is the top-level container for a discovered service.
type Discovery struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Type        DiscoveryType       `json:"type"`        // "ui" or "api"
	BaseURL     string              `json:"base_url"`
	Description string              `json:"description"`
	Auth        *DiscoveryAuth      `json:"auth,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
	UpdatedAt   time.Time           `json:"updated_at"`
	Versions    []DiscoveryVersion  `json:"versions"`
}

// DiscoveryAuth stores authentication configuration for discovery crawling.
type DiscoveryAuth struct {
	// Strategy: "none", "sso_form", "cookie", "bearer", "basic", "oidc"
	Strategy      string `json:"strategy"`
	// SSO form login fields
	LoginURL      string `json:"login_url,omitempty"`       // URL of the login page (may differ from base URL)
	UsernameField string `json:"username_field,omitempty"`  // CSS selector for username input
	PasswordField string `json:"password_field,omitempty"`  // CSS selector for password input
	SubmitButton  string `json:"submit_button,omitempty"`   // CSS selector for submit button
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	PostLoginWait string `json:"post_login_wait,omitempty"` // selector to wait for after login
	// Cookie / Bearer / Basic
	CookieName    string `json:"cookie_name,omitempty"`
	CookieValue   string `json:"cookie_value,omitempty"`
	CookieDomain  string `json:"cookie_domain,omitempty"`
	BearerToken   string `json:"bearer_token,omitempty"`
	// OIDC
	Provider      string `json:"provider,omitempty"`  // "entra", "keycloak", "generic"
	Scopes        string `json:"scopes,omitempty"`
	CredentialRef string `json:"credential_ref,omitempty"`
	// Token injection: "header", "cookie", "storage"
	TokenInjection string `json:"token_injection,omitempty"`
	// ShowBrowser: if true, run Playwright in non-headless mode (visible browser)
	ShowBrowser bool `json:"show_browser,omitempty"`
}

// SSOSession stores a Playwright browser session (cookies + localStorage) for reuse.
type SSOSession struct {
	Domain       string    `json:"domain"`        // e.g. "myapp.example.com"
	StorageState string    `json:"storage_state"`  // JSON blob from context.storageState()
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// SSOSessionTTL is the default time-to-live for saved SSO sessions.
const SSOSessionTTL = 24 * time.Hour

// DiscoveryVersion is one snapshot of a discovery.
type DiscoveryVersion struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
	// UI discovery results
	Pages []DiscoveredPage `json:"pages,omitempty"`
	// API discovery results
	Endpoints []DiscoveredEndpoint `json:"endpoints,omitempty"`
	// Generated test cases
	TestCases []TestCase `json:"test_cases,omitempty"`
}

// ── UI Discovery types ──

// DiscoveredPage represents a page found during UI crawling.
type DiscoveredPage struct {
	URL         string              `json:"url"`
	Path        string              `json:"path"`
	Title       string              `json:"title"`
	StatusCode  int                 `json:"status_code"`
	ContentType string              `json:"content_type"`
	Links       []string            `json:"links,omitempty"`
	Selected    bool                `json:"selected"`   // user-selected for deep discovery
	Elements    []DiscoveredElement `json:"elements,omitempty"`
	Screenshot  string              `json:"screenshot,omitempty"` // file path
}

// DiscoveredElement represents a UI element found on a page.
type DiscoveredElement struct {
	Tag         string            `json:"tag"`          // "input", "button", "a", "form", "select"
	Type        string            `json:"type"`         // input type: "text", "password", "submit"
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Classes     string            `json:"classes"`
	Text        string            `json:"text"`
	Href        string            `json:"href,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Required    bool              `json:"required"`
	Selector    string            `json:"selector"`     // CSS selector
	Attributes  map[string]string `json:"attributes,omitempty"`
}

// ── API Discovery types ──

// DiscoveredEndpoint represents an API endpoint from an OpenAPI/Swagger spec.
type DiscoveredEndpoint struct {
	Path        string                    `json:"path"`
	Method      string                    `json:"method"`
	OperationID string                    `json:"operation_id"`
	Summary     string                    `json:"summary"`
	Description string                    `json:"description"`
	Tags        []string                  `json:"tags"`
	Parameters  []EndpointParam           `json:"parameters,omitempty"`
	RequestBody *EndpointBody             `json:"request_body,omitempty"`
	Responses   map[string]EndpointResp   `json:"responses,omitempty"`
	Security    []map[string][]string     `json:"security,omitempty"`
	TestData    map[string]interface{}    `json:"test_data,omitempty"` // generated sample data
}

// EndpointParam is a query/path/header parameter.
type EndpointParam struct {
	Name        string      `json:"name"`
	In          string      `json:"in"` // "query", "path", "header", "cookie"
	Required    bool        `json:"required"`
	Type        string      `json:"type"`
	Format      string      `json:"format,omitempty"`
	Description string      `json:"description"`
	Example     interface{} `json:"example,omitempty"`
	Schema      interface{} `json:"schema,omitempty"`
}

// EndpointBody is the request body schema.
type EndpointBody struct {
	ContentType string      `json:"content_type"`
	Required    bool        `json:"required"`
	Schema      interface{} `json:"schema,omitempty"`
	Example     interface{} `json:"example,omitempty"`
}

// EndpointResp is a possible response.
type EndpointResp struct {
	Description string      `json:"description"`
	ContentType string      `json:"content_type,omitempty"`
	Schema      interface{} `json:"schema,omitempty"`
}
