package security

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// KeyCloakProvider implements OIDC for Keycloak.
type KeyCloakProvider struct {
	serverURL   string
	realm       string
	clientID    string
	redirectURI string
	scopes      []string
	tokenCache  *TokenCache
	httpClient  *http.Client
}

// NewKeyCloakProvider creates a new Keycloak OIDC provider.
func NewKeyCloakProvider(serverURL, realm, clientID, redirectURI string, scopes []string, cache *TokenCache) *KeyCloakProvider {
	client := ProxiedHTTPClient()
	client.Timeout = 30 * time.Second
	return &KeyCloakProvider{
		serverURL:   strings.TrimRight(serverURL, "/"),
		realm:       realm,
		clientID:    clientID,
		redirectURI: redirectURI,
		scopes:      scopes,
		tokenCache:  cache,
		httpClient:  client,
	}
}

func (k *KeyCloakProvider) Name() string { return "keycloak" }

func (k *KeyCloakProvider) baseURL() string {
	return fmt.Sprintf("%s/realms/%s/protocol/openid-connect", k.serverURL, k.realm)
}

func (k *KeyCloakProvider) authorizeURL() string {
	return k.baseURL() + "/auth"
}

func (k *KeyCloakProvider) tokenURL() string {
	return k.baseURL() + "/token"
}

func (k *KeyCloakProvider) logoutURL() string {
	return k.baseURL() + "/logout"
}

func (k *KeyCloakProvider) GetToken(ctx context.Context, scope string) (*Token, error) {
	cacheKey := "keycloak:" + k.realm + ":" + scope
	if token := k.tokenCache.Get(cacheKey); token != nil && !token.IsExpired() {
		return token, nil
	}

	if token := k.tokenCache.Get(cacheKey); token != nil && token.RefreshToken != "" {
		refreshed, err := k.RefreshToken(ctx, token.RefreshToken)
		if err == nil {
			k.tokenCache.Set(cacheKey, refreshed)
			return refreshed, nil
		}
	}

	return nil, fmt.Errorf("no valid token available, initiate auth flow")
}

func (k *KeyCloakProvider) DeviceAuth(ctx context.Context) (*DeviceCode, error) {
	deviceURL := k.baseURL() + "/auth/device"

	data := url.Values{
		"client_id": {k.clientID},
		"scope":     {strings.Join(k.scopes, " ")},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deviceURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := k.httpClient.Do(req)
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

func (k *KeyCloakProvider) AuthCodePKCE(ctx context.Context) (*Token, error) {
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}

	state, err := generateRandomString(32)
	if err != nil {
		return nil, err
	}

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
			errCh <- fmt.Errorf("no authorization code")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><h1>Authentication successful!</h1><p>You can close this window.</p></body></html>"))
		codeCh <- code
	})

	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	params := url.Values{
		"client_id":             {k.clientID},
		"response_type":        {"code"},
		"redirect_uri":         {callbackURL},
		"scope":                {strings.Join(k.scopes, " ")},
		"state":                {state},
		"code_challenge":       {challenge},
		"code_challenge_method": {"S256"},
	}

	_ = k.authorizeURL() + "?" + params.Encode() // open in browser

	select {
	case code := <-codeCh:
		return k.exchangeCode(ctx, code, verifier, callbackURL)
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *KeyCloakProvider) ClientCredentials(ctx context.Context, scopes []string) (*Token, error) {
	data := url.Values{
		"client_id":  {k.clientID},
		"scope":      {strings.Join(scopes, " ")},
		"grant_type": {"client_credentials"},
	}

	return k.doTokenRequest(ctx, data)
}

func (k *KeyCloakProvider) RefreshToken(ctx context.Context, refreshToken string) (*Token, error) {
	data := url.Values{
		"client_id":     {k.clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}

	return k.doTokenRequest(ctx, data)
}

func (k *KeyCloakProvider) Logout(ctx context.Context) error {
	cacheKey := "keycloak:" + k.realm
	token := k.tokenCache.Get(cacheKey + ":openid")

	if token != nil && token.RefreshToken != "" {
		data := url.Values{
			"client_id":     {k.clientID},
			"refresh_token": {token.RefreshToken},
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.logoutURL(), strings.NewReader(data.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := k.httpClient.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
	}

	k.tokenCache.Clear("keycloak:" + k.realm)
	return nil
}

func (k *KeyCloakProvider) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (*Token, error) {
	data := url.Values{
		"client_id":     {k.clientID},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}

	token, err := k.doTokenRequest(ctx, data)
	if err != nil {
		return nil, err
	}

	cacheKey := "keycloak:" + k.realm + ":" + strings.Join(k.scopes, " ")
	k.tokenCache.Set(cacheKey, token)

	return token, nil
}

func (k *KeyCloakProvider) doTokenRequest(ctx context.Context, data url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.tokenURL(), strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := k.httpClient.Do(req)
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
