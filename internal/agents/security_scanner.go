package agents

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// SecurityScanner performs security checks: headers, TLS, secrets-in-response.
type SecurityScanner struct {
	BaseAgent
}

// NewSecurityScanner creates a SecurityScanner agent.
func NewSecurityScanner(eventBus *core.EventBus, deps *Deps) *SecurityScanner {
	return &SecurityScanner{
		BaseAgent: NewBaseAgent(
			"SecurityScanner",
			"Security validation: secrets in responses, CORS, CSP, TLS, auth tokens",
			[]string{"check_secrets", "check_cors", "check_csp", "check_tls", "check_auth_tokens"},
			eventBus,
			deps,
		),
	}
}

// finding represents a single security issue.
type finding struct {
	Severity string `json:"severity"` // "high", "medium", "low", "info"
	Category string `json:"category"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

// secret patterns to detect in response bodies
var secretPatterns = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"AWS Access Key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"AWS Secret Key", regexp.MustCompile(`(?i)aws_secret_access_key\s*[:=]\s*\S{20,}`)},
	{"Generic API Key", regexp.MustCompile(`(?i)(api[_-]?key|apikey)\s*[:=]\s*["']?\S{16,}`)},
	{"Bearer Token", regexp.MustCompile(`(?i)bearer\s+[a-zA-Z0-9\-_.]{20,}`)},
	{"Private Key", regexp.MustCompile(`-----BEGIN (RSA |EC |DSA )?PRIVATE KEY-----`)},
	{"JWT in URL", regexp.MustCompile(`eyJ[a-zA-Z0-9_-]{10,}\.[a-zA-Z0-9_-]{10,}\.[a-zA-Z0-9_-]{10,}`)},
	{"Password in URL", regexp.MustCompile(`(?i)(password|passwd|pwd)\s*[:=]\s*\S{4,}`)},
	{"Connection String", regexp.MustCompile(`(?i)(mongodb|postgres|mysql|redis)://\S+:\S+@`)},
}

func (s *SecurityScanner) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	s.setStatus(core.AgentStatusRunning)
	defer s.setStatus(core.AgentStatusIdle)

	targetURL, _ := job.Params["url"].(string)
	if targetURL == "" {
		return nil, fmt.Errorf("SecurityScanner requires 'url' parameter")
	}

	s.emitProgress(ctx, 0.1, fmt.Sprintf("Scanning: %s", targetURL))

	var findings []finding
	sevHigh, sevMed, sevLow := 0, 0, 0

	// 1. Make HTTP request to collect headers and body
	s.emitProgress(ctx, 0.2, "Fetching target for header analysis")
	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 15 * time.Second

	req, err := http.NewRequestWithContext(ctx, "GET", targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request to target: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	bodyStr := string(bodyBytes)

	// 2. Check security headers
	s.emitProgress(ctx, 0.4, "Checking security headers")

	headerChecks := []struct {
		header   string
		severity string
		title    string
	}{
		{"Content-Security-Policy", "medium", "Missing Content-Security-Policy header"},
		{"X-Frame-Options", "medium", "Missing X-Frame-Options header"},
		{"X-Content-Type-Options", "low", "Missing X-Content-Type-Options header"},
		{"Strict-Transport-Security", "medium", "Missing HSTS header"},
		{"X-XSS-Protection", "low", "Missing X-XSS-Protection header"},
		{"Referrer-Policy", "low", "Missing Referrer-Policy header"},
		{"Permissions-Policy", "low", "Missing Permissions-Policy header"},
	}

	for _, hc := range headerChecks {
		if resp.Header.Get(hc.header) == "" {
			findings = append(findings, finding{
				Severity: hc.severity,
				Category: "headers",
				Title:    hc.title,
				Detail:   fmt.Sprintf("The response from %s does not include the %s header", targetURL, hc.header),
			})
			switch hc.severity {
			case "high":
				sevHigh++
			case "medium":
				sevMed++
			case "low":
				sevLow++
			}
		}
	}

	// Check CORS
	if cors := resp.Header.Get("Access-Control-Allow-Origin"); cors == "*" {
		findings = append(findings, finding{
			Severity: "medium",
			Category: "cors",
			Title:    "Overly permissive CORS: Access-Control-Allow-Origin: *",
			Detail:   "Wildcard CORS allows any origin to make requests",
		})
		sevMed++
	}

	// Check server header disclosure
	if serverHeader := resp.Header.Get("Server"); serverHeader != "" {
		findings = append(findings, finding{
			Severity: "low",
			Category: "headers",
			Title:    "Server header discloses technology",
			Detail:   fmt.Sprintf("Server: %s", serverHeader),
		})
		sevLow++
	}

	// 3. Check TLS
	s.emitProgress(ctx, 0.6, "Checking TLS configuration")
	if strings.HasPrefix(targetURL, "https://") {
		tlsFindings := s.checkTLS(targetURL)
		for _, f := range tlsFindings {
			findings = append(findings, f)
			switch f.Severity {
			case "high":
				sevHigh++
			case "medium":
				sevMed++
			case "low":
				sevLow++
			}
		}
	}

	// 4. Scan for secrets in response body
	s.emitProgress(ctx, 0.8, "Scanning for secrets in response")
	for _, sp := range secretPatterns {
		if sp.pattern.MatchString(bodyStr) {
			findings = append(findings, finding{
				Severity: "high",
				Category: "secrets",
				Title:    fmt.Sprintf("Potential %s found in response body", sp.name),
				Detail:   "Secret pattern detected in response content",
			})
			sevHigh++
		}
	}

	s.emitProgress(ctx, 1.0, "Security scan complete")

	data := map[string]interface{}{
		"target_url":      targetURL,
		"status_code":     resp.StatusCode,
		"findings":        findings,
		"findings_count":  len(findings),
		"severity_high":   sevHigh,
		"severity_medium": sevMed,
		"severity_low":    sevLow,
	}

	// LLM summary
	if len(findings) > 0 && s.deps.LLM != nil && s.deps.LLM.Available() {
		summaryParts := make([]string, 0, len(findings))
		for _, f := range findings {
			summaryParts = append(summaryParts, fmt.Sprintf("[%s] %s: %s", f.Severity, f.Title, f.Detail))
		}
		llmResp, err := s.deps.LLM.Complete(ctx,
			"You are a security engineer. Summarize these findings and suggest the top 3 remediations.",
			strings.Join(summaryParts, "\n"),
		)
		if err == nil {
			data["ai_summary"] = llmResp.Content
		}
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}

func (s *SecurityScanner) checkTLS(targetURL string) []finding {
	host := strings.TrimPrefix(targetURL, "https://")
	if idx := strings.Index(host, "/"); idx > 0 {
		host = host[:idx]
	}
	if !strings.Contains(host, ":") {
		host += ":443"
	}

	conn, err := tls.DialWithDialer(
		&net.Dialer{Timeout: 10 * time.Second},
		"tcp", host,
		// InsecureSkipVerify intentionally set so we can connect and inspect
		// even misconfigured/expired endpoints — the whole point of this check
		// is to report certificate issues, not to trust them.
		&tls.Config{InsecureSkipVerify: true}, // #nosec G402 -- TLS inspection probe
	)
	if err != nil {
		return []finding{{
			Severity: "high",
			Category: "tls",
			Title:    "TLS connection failed",
			Detail:   err.Error(),
		}}
	}
	defer conn.Close()

	state := conn.ConnectionState()
	var findings []finding

	// Check TLS version
	switch state.Version {
	case tls.VersionTLS10:
		findings = append(findings, finding{
			Severity: "high",
			Category: "tls",
			Title:    "TLS 1.0 in use (deprecated)",
			Detail:   "Server supports TLS 1.0, which is vulnerable to BEAST and POODLE attacks",
		})
	case tls.VersionTLS11:
		findings = append(findings, finding{
			Severity: "medium",
			Category: "tls",
			Title:    "TLS 1.1 in use (deprecated)",
			Detail:   "Server supports TLS 1.1, which is deprecated",
		})
	}

	// Check certificate expiry
	for _, cert := range state.PeerCertificates {
		if cert.IsCA {
			continue
		}
		daysUntilExpiry := int(time.Until(cert.NotAfter).Hours() / 24)
		if daysUntilExpiry < 0 {
			findings = append(findings, finding{
				Severity: "high",
				Category: "tls",
				Title:    "Certificate expired",
				Detail:   fmt.Sprintf("Certificate for %s expired %d days ago", cert.Subject.CommonName, -daysUntilExpiry),
			})
		} else if daysUntilExpiry < 30 {
			findings = append(findings, finding{
				Severity: "medium",
				Category: "tls",
				Title:    "Certificate expiring soon",
				Detail:   fmt.Sprintf("Certificate for %s expires in %d days", cert.Subject.CommonName, daysUntilExpiry),
			})
		}
	}

	return findings
}
