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

// GenericOIDCProvider implements OIDC for any compliant issuer.
type GenericOIDCProvider struct {
	issuerURL   string
	clientID    string
	redirectURI string
	scopes      []string
	tokenCache  *TokenCache
	httpClient  *http.Client

	// Discovered endpoints
	authEndpoint  string
	tokenEndpoint string
}

// NewGenericOIDCProvider creates a provider that discovers endpoints from the issuer.
func NewGenericOIDCProvider(issuerURL, clientID, redirectURI string, scopes []string, cache *TokenCache) (*GenericOIDCProvider, error) {
	client := ProxiedHTTPClient()
	client.Timeout = 30 * time.Second
	p := &GenericOIDCProvider{
		issuerURL:   strings.TrimRight(issuerURL, "/"),
		clientID:    clientID,
		redirectURI: redirectURI,
		scopes:      scopes,
		tokenCache:  cache,
		httpClient:  client,
	}

	if err := p.discover(); err != nil {
		return nil, fmt.Errorf("OIDC discovery: %w", err)
	}

	return p, nil
}

func (g *GenericOIDCProvider) Name() string { return "generic" }

func (g *GenericOIDCProvider) discover() error {
	wellKnown := g.issuerURL + "/.well-known/openid-configuration"

	resp, err := g.httpClient.Get(wellKnown)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var config struct {
		AuthEndpoint  string `json:"authorization_endpoint"`
		TokenEndpoint string `json:"token_endpoint"`
	}

	if err := json.Unmarshal(body, &config); err != nil {
		return err
	}

	g.authEndpoint = config.AuthEndpoint
	g.tokenEndpoint = config.TokenEndpoint
	return nil
}

func (g *GenericOIDCProvider) GetToken(ctx context.Context, scope string) (*Token, error) {
	cacheKey := "generic:" + g.issuerURL + ":" + scope
	if token := g.tokenCache.Get(cacheKey); token != nil && !token.IsExpired() {
		return token, nil
	}

	if token := g.tokenCache.Get(cacheKey); token != nil && token.RefreshToken != "" {
		refreshed, err := g.RefreshToken(ctx, token.RefreshToken)
		if err == nil {
			g.tokenCache.Set(cacheKey, refreshed)
			return refreshed, nil
		}
	}

	return nil, fmt.Errorf("no valid token available, initiate auth flow")
}

func (g *GenericOIDCProvider) DeviceAuth(_ context.Context) (*DeviceCode, error) {
	return nil, fmt.Errorf("device auth not supported for generic OIDC — use AuthCodePKCE")
}

func (g *GenericOIDCProvider) AuthCodePKCE(ctx context.Context) (*Token, error) {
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
		return nil, err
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
		_, _ = w.Write([]byte("<html><body><h1>Authentication successful!</h1></body></html>"))
		codeCh <- code
	})

	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	params := url.Values{
		"client_id":             {g.clientID},
		"response_type":        {"code"},
		"redirect_uri":         {callbackURL},
		"scope":                {strings.Join(g.scopes, " ")},
		"state":                {state},
		"code_challenge":       {challenge},
		"code_challenge_method": {"S256"},
	}

	_ = g.authEndpoint + "?" + params.Encode()

	select {
	case code := <-codeCh:
		return g.exchangeCode(ctx, code, verifier, callbackURL)
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *GenericOIDCProvider) ClientCredentials(ctx context.Context, scopes []string) (*Token, error) {
	data := url.Values{
		"client_id":  {g.clientID},
		"scope":      {strings.Join(scopes, " ")},
		"grant_type": {"client_credentials"},
	}

	return g.doTokenRequest(ctx, data)
}

func (g *GenericOIDCProvider) RefreshToken(ctx context.Context, refreshToken string) (*Token, error) {
	data := url.Values{
		"client_id":     {g.clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}

	return g.doTokenRequest(ctx, data)
}

func (g *GenericOIDCProvider) Logout(_ context.Context) error {
	g.tokenCache.Clear("generic:" + g.issuerURL)
	return nil
}

func (g *GenericOIDCProvider) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (*Token, error) {
	data := url.Values{
		"client_id":     {g.clientID},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}

	token, err := g.doTokenRequest(ctx, data)
	if err != nil {
		return nil, err
	}

	cacheKey := "generic:" + g.issuerURL + ":" + strings.Join(g.scopes, " ")
	g.tokenCache.Set(cacheKey, token)
	return token, nil
}

func (g *GenericOIDCProvider) doTokenRequest(ctx context.Context, data url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenEndpoint, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := g.httpClient.Do(req)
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
