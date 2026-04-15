package security

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const defaultProxyURL = ""

// isLocalHost returns true if the host portion of the URL is a loopback or
// local address that should bypass the corporate proxy.
func isLocalHost(host string) bool {
	// Strip port if present
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.TrimSpace(strings.ToLower(h))
	if h == "localhost" || h == "" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// ProxyTransport returns an *http.Transport configured with the corporate proxy.
// Pass insecure=true only when the user has explicitly enabled InsecureSkipTLS
// in their proxy configuration (e.g. behind a corporate MITM proxy).
// Localhost / loopback addresses bypass the proxy automatically.
func ProxyTransport(tlsConfig *tls.Config, insecure bool) *http.Transport {
	var proxyURL *url.URL
	if defaultProxyURL != "" {
		proxyURL, _ = url.Parse(defaultProxyURL)
	}

	if tlsConfig == nil {
		tlsConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	}
	// Only skip TLS verification when the user has explicitly opted in via
	// Settings → Proxy → "Skip TLS verification". Default is false.
	tlsConfig.InsecureSkipVerify = insecure // #nosec G402 -- user-controlled opt-in

	return &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			if isLocalHost(req.URL.Host) {
				return nil, nil // direct connection, no proxy
			}
			// Fallback to environment variables if no valid default proxy is set
			if proxyURL != nil && proxyURL.String() != "" {
				return proxyURL, nil
			}
			return http.ProxyFromEnvironment(req)
		},
		TLSClientConfig: tlsConfig,
	}
}

// ProxiedHTTPClient returns an *http.Client pre-configured with the corporate proxy.
// TLS verification is enabled by default; pass insecure=true only when the user
// has explicitly enabled insecure_skip_tls in their proxy configuration.
func ProxiedHTTPClient(insecure ...bool) *http.Client {
	skip := len(insecure) > 0 && insecure[0]
	return &http.Client{
		Transport: ProxyTransport(nil, skip),
	}
}

