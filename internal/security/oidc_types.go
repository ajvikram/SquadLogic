package security

import (
	"context"
	"time"
)

// Token represents an OAuth2/OIDC token.
type Token struct {
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	Scopes       []string  `json:"scopes"`
}

// IsExpired checks if the token has expired (with 30s buffer).
func (t *Token) IsExpired() bool {
	return time.Now().After(t.ExpiresAt.Add(-30 * time.Second))
}

// DeviceCode represents a device authorization response.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// OIDCProvider defines the interface for OIDC authentication.
type OIDCProvider interface {
	// Name returns the provider name.
	Name() string
	// GetToken returns a valid token, refreshing if expired.
	GetToken(ctx context.Context, scope string) (*Token, error)
	// DeviceAuth initiates device code flow (desktop apps without browser).
	DeviceAuth(ctx context.Context) (*DeviceCode, error)
	// AuthCodePKCE initiates Auth Code + PKCE flow (desktop with browser).
	AuthCodePKCE(ctx context.Context) (*Token, error)
	// ClientCredentials for service-to-service auth.
	ClientCredentials(ctx context.Context, scopes []string) (*Token, error)
	// RefreshToken refreshes an existing token.
	RefreshToken(ctx context.Context, refreshToken string) (*Token, error)
	// Logout invalidates the current session.
	Logout(ctx context.Context) error
}

// AuthMethod defines which auth method to use for an API call.
type AuthMethod string

const (
	AuthMethodOIDC          AuthMethod = "oidc"
	AuthMethodBasic         AuthMethod = "basic"
	AuthMethodAPIKey        AuthMethod = "api_key"
	AuthMethodBearerToken   AuthMethod = "bearer_token"
	AuthMethodClientCert    AuthMethod = "client_cert"
)
