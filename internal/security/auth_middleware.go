package security

import (
	"encoding/base64"
	"fmt"
	"net/http"
)

// AuthMiddleware injects authentication credentials into outgoing HTTP requests.
type AuthMiddleware struct {
	oidcProviders   map[string]OIDCProvider
	credentialStore *CredentialStore
	certManager     *CertManager
	defaultProvider string
}

// NewAuthMiddleware creates a new auth middleware.
func NewAuthMiddleware(defaultProvider string, credStore *CredentialStore, certMgr *CertManager) *AuthMiddleware {
	return &AuthMiddleware{
		oidcProviders:   make(map[string]OIDCProvider),
		credentialStore: credStore,
		certManager:     certMgr,
		defaultProvider: defaultProvider,
	}
}

// RegisterOIDCProvider adds an OIDC provider.
func (am *AuthMiddleware) RegisterOIDCProvider(provider OIDCProvider) {
	am.oidcProviders[provider.Name()] = provider
}

// AuthConfig defines how to authenticate a specific request.
type AuthRequestConfig struct {
	Method       AuthMethod `json:"method"`
	Provider     string     `json:"provider,omitempty"`     // OIDC provider name
	Scope        string     `json:"scope,omitempty"`        // OIDC scope
	CredentialRef string    `json:"credential_ref,omitempty"` // vault credential name
	APIKeyHeader  string    `json:"api_key_header,omitempty"` // header name for API key
}

// Apply adds auth to an HTTP request based on the config.
func (am *AuthMiddleware) Apply(req *http.Request, cfg *AuthRequestConfig) error {
	if cfg == nil {
		cfg = &AuthRequestConfig{Method: AuthMethodOIDC, Provider: am.defaultProvider}
	}

	switch cfg.Method {
	case AuthMethodOIDC:
		return am.applyOIDC(req, cfg)
	case AuthMethodBasic:
		return am.applyBasic(req, cfg)
	case AuthMethodAPIKey:
		return am.applyAPIKey(req, cfg)
	case AuthMethodBearerToken:
		return am.applyBearer(req, cfg)
	default:
		return fmt.Errorf("unsupported auth method: %s", cfg.Method)
	}
}

func (am *AuthMiddleware) applyOIDC(req *http.Request, cfg *AuthRequestConfig) error {
	providerName := cfg.Provider
	if providerName == "" {
		providerName = am.defaultProvider
	}

	provider, ok := am.oidcProviders[providerName]
	if !ok {
		return fmt.Errorf("OIDC provider %q not registered", providerName)
	}

	scope := cfg.Scope
	if scope == "" {
		scope = "openid"
	}

	token, err := provider.GetToken(req.Context(), scope)
	if err != nil {
		return fmt.Errorf("get OIDC token: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	return nil
}

func (am *AuthMiddleware) applyBasic(req *http.Request, cfg *AuthRequestConfig) error {
	if cfg.CredentialRef == "" {
		return fmt.Errorf("basic auth requires credential_ref")
	}

	value, err := am.credentialStore.Get(cfg.CredentialRef, "auth_middleware")
	if err != nil {
		return err
	}

	// Credential value format: "username:password"
	encoded := base64.StdEncoding.EncodeToString(value)
	req.Header.Set("Authorization", "Basic "+encoded)
	return nil
}

func (am *AuthMiddleware) applyAPIKey(req *http.Request, cfg *AuthRequestConfig) error {
	if cfg.CredentialRef == "" {
		return fmt.Errorf("API key auth requires credential_ref")
	}

	value, err := am.credentialStore.Get(cfg.CredentialRef, "auth_middleware")
	if err != nil {
		return err
	}

	header := cfg.APIKeyHeader
	if header == "" {
		header = "X-API-Key"
	}

	req.Header.Set(header, string(value))
	return nil
}

func (am *AuthMiddleware) applyBearer(req *http.Request, cfg *AuthRequestConfig) error {
	if cfg.CredentialRef == "" {
		return fmt.Errorf("bearer token auth requires credential_ref")
	}

	value, err := am.credentialStore.Get(cfg.CredentialRef, "auth_middleware")
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+string(value))
	return nil
}
