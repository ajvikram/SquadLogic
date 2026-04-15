package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// EntraProvider implements OIDC for Microsoft Entra ID (Azure AD).
type EntraProvider struct {
	tenantID    string
	clientID    string
	redirectURI string
	scopes      []string
	tokenCache  *TokenCache
	httpClient  *http.Client
}

// NewEntraProvider creates a new Microsoft Entra OIDC provider.
func NewEntraProvider(tenantID, clientID, redirectURI string, scopes []string, cache *TokenCache) *EntraProvider {
	client := ProxiedHTTPClient()
	client.Timeout = 30 * time.Second
	return &EntraProvider{
		tenantID:    tenantID,
		clientID:    clientID,
		redirectURI: redirectURI,
		scopes:      scopes,
		tokenCache:  cache,
		httpClient:  client,
	}
}

func (e *EntraProvider) Name() string { return "entra" }

func (e *EntraProvider) authorizeURL() string {
	return fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/authorize", e.tenantID)
}

func (e *EntraProvider) tokenURL() string {
	return fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", e.tenantID)
}

func (e *EntraProvider) deviceCodeURL() string {
	return fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/devicecode", e.tenantID)
}

func (e *EntraProvider) GetToken(ctx context.Context, scope string) (*Token, error) {
	cacheKey := "entra:" + e.tenantID + ":" + scope
	if token := e.tokenCache.Get(cacheKey); token != nil && !token.IsExpired() {
		return token, nil
	}

	// Try refresh if we have a cached expired token
	if token := e.tokenCache.Get(cacheKey); token != nil && token.RefreshToken != "" {
		refreshed, err := e.RefreshToken(ctx, token.RefreshToken)
		if err == nil {
			e.tokenCache.Set(cacheKey, refreshed)
			return refreshed, nil
		}
	}

	return nil, fmt.Errorf("no valid token available, initiate auth flow")
}

func (e *EntraProvider) DeviceAuth(ctx context.Context) (*DeviceCode, error) {
	data := url.Values{
		"client_id": {e.clientID},
		"scope":     {strings.Join(e.scopes, " ")},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.deviceCodeURL(), strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("device auth failed: %s", string(body))
	}

	var dc DeviceCode
	if err := json.Unmarshal(body, &dc); err != nil {
		return nil, err
	}

	return &dc, nil
}

func (e *EntraProvider) AuthCodePKCE(ctx context.Context) (*Token, error) {
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}

	state, err := generateRandomString(32)
	if err != nil {
		return nil, err
	}

	// Start local callback server
	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("start callback server: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	callbackURL := fmt.Sprintf("http://localhost:%d/callback", port)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			errCh <- fmt.Errorf("state mismatch")
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			errCh <- fmt.Errorf("no authorization code received")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><h1>Authentication successful!</h1><p>You can close this window.</p></body></html>"))
		codeCh <- code
	})

	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	// Build authorize URL
	params := url.Values{
		"client_id":             {e.clientID},
		"response_type":        {"code"},
		"redirect_uri":         {callbackURL},
		"scope":                {strings.Join(e.scopes, " ")},
		"state":                {state},
		"code_challenge":       {challenge},
		"code_challenge_method": {"S256"},
	}

	authURL := e.authorizeURL() + "?" + params.Encode()
	_ = authURL // In real app: open browser with pkg/browser

	select {
	case code := <-codeCh:
		return e.exchangeCode(ctx, code, verifier, callbackURL)
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e *EntraProvider) ClientCredentials(ctx context.Context, scopes []string) (*Token, error) {
	data := url.Values{
		"client_id":  {e.clientID},
		"scope":      {strings.Join(scopes, " ")},
		"grant_type": {"client_credentials"},
	}

	return e.doTokenRequest(ctx, data)
}

func (e *EntraProvider) RefreshToken(ctx context.Context, refreshToken string) (*Token, error) {
	data := url.Values{
		"client_id":     {e.clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"scope":         {strings.Join(e.scopes, " ")},
	}

	return e.doTokenRequest(ctx, data)
}

func (e *EntraProvider) Logout(_ context.Context) error {
	e.tokenCache.Clear("entra:" + e.tenantID)
	return nil
}

func (e *EntraProvider) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (*Token, error) {
	data := url.Values{
		"client_id":     {e.clientID},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}

	token, err := e.doTokenRequest(ctx, data)
	if err != nil {
		return nil, err
	}

	cacheKey := "entra:" + e.tenantID + ":" + strings.Join(e.scopes, " ")
	e.tokenCache.Set(cacheKey, token)

	return token, nil
}

func (e *EntraProvider) doTokenRequest(ctx context.Context, data url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.tokenURL(), strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token request failed (%d): %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		Scope        string `json:"scope"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, err
	}

	return &Token{
		AccessToken:  tokenResp.AccessToken,
		TokenType:    tokenResp.TokenType,
		RefreshToken: tokenResp.RefreshToken,
		IDToken:      tokenResp.IDToken,
		ExpiresAt:    time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second),
		Scopes:       strings.Split(tokenResp.Scope, " "),
	}, nil
}

// --- PKCE helpers ---

func generatePKCE() (verifier, challenge string, err error) {
	verifier, err = generateRandomString(64)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(hash[:])
	return verifier, challenge, nil
}

func generateRandomString(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b)[:length], nil
}
