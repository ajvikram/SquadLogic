package utils

import (
	"fmt"
	"net/http"
	"time"

	"github.com/squadlogic/squadlogic/internal/security"
)

// HTTPClient is a shared HTTP client with auth injection, retry, proxy, and TLS config.
type HTTPClient struct {
	client         *http.Client
	authMiddleware *security.AuthMiddleware
	certManager    *security.CertManager
	maxRetries     int
}

// NewHTTPClient creates a new auth-injecting HTTP client routed through the corporate proxy.
func NewHTTPClient(authMW *security.AuthMiddleware, certMgr *security.CertManager) *HTTPClient {
	client := security.ProxiedHTTPClient()
	client.Timeout = 30 * time.Second
	return &HTTPClient{
		client:         client,
		authMiddleware: authMW,
		certManager:    certMgr,
		maxRetries:     3,
	}
}

// Do executes an HTTP request with auth injection and retries.
func (hc *HTTPClient) Do(req *http.Request, authCfg *security.AuthRequestConfig) (*http.Response, error) {
	if hc.authMiddleware != nil && authCfg != nil {
		if err := hc.authMiddleware.Apply(req, authCfg); err != nil {
			return nil, fmt.Errorf("apply auth: %w", err)
		}
	}

	var lastErr error
	for attempt := 0; attempt <= hc.maxRetries; attempt++ {
		resp, err := hc.client.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
			continue
		}

		// Retry on 5xx
		if resp.StatusCode >= 500 && attempt < hc.maxRetries {
			resp.Body.Close()
			time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
			lastErr = fmt.Errorf("server error: %d", resp.StatusCode)
			continue
		}

		return resp, nil
	}

	return nil, fmt.Errorf("request failed after %d attempts: %w", hc.maxRetries+1, lastErr)
}

// WithTLS configures the client to use a specific TLS cert, keeping proxy settings.
func (hc *HTTPClient) WithTLS(certName string) error {
	if hc.certManager == nil {
		return fmt.Errorf("no cert manager configured")
	}

	tlsCfg, err := hc.certManager.TLSConfig(certName)
	if err != nil {
		return err
	}

	// Keep proxy routing while adding the custom TLS cert.
	// InsecureSkipVerify is NOT set here — it must be explicitly enabled
	// by the user via the proxy insecure_skip_tls setting if needed.
	hc.client.Transport = security.ProxyTransport(tlsCfg, false)

	return nil
}
