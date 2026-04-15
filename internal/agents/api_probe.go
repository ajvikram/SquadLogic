package agents

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// APIProbe performs REST/gRPC/GraphQL API testing and validation.
type APIProbe struct {
	BaseAgent
}

// NewAPIProbe creates an APIProbe agent.
func NewAPIProbe(eventBus *core.EventBus, deps *Deps) *APIProbe {
	return &APIProbe{
		BaseAgent: NewBaseAgent(
			"APIProbe",
			"REST/gRPC/GraphQL API testing and validation",
			[]string{"http_request", "grpc_call", "graphql_query", "schema_validate", "latency_measure"},
			eventBus,
			deps,
		),
	}
}

func (a *APIProbe) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	a.setStatus(core.AgentStatusRunning)
	defer a.setStatus(core.AgentStatusIdle)

	method, _ := job.Params["method"].(string)
	url, _ := job.Params["url"].(string)
	body, _ := job.Params["body"].(string)
	headersRaw, _ := job.Params["headers"].(map[string]interface{})
	expectStatus := 0
	if es, ok := job.Params["expect_status"].(float64); ok {
		expectStatus = int(es)
	}

	if url == "" {
		return nil, fmt.Errorf("APIProbe requires 'url' parameter")
	}
	if method == "" {
		method = "GET"
	}
	method = strings.ToUpper(method)

	a.emitProgress(ctx, 0.1, fmt.Sprintf("Preparing %s %s", method, url))

	// Resolve SSO/auth if configured
	auth, authErr := resolveTestAuth(ctx, a.deps, job.Params)
	if authErr != nil {
		a.emitProgress(ctx, 0.15, "SSO auth warning: "+authErr.Error())
	}

	// Build the HTTP request
	var reqBody io.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	// Apply custom headers
	for k, v := range headersRaw {
		if sv, ok := v.(string); ok {
			req.Header.Set(k, sv)
		}
	}
	if body != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	applyAuthToRequest(req, auth)

	// Use the shared proxied HTTP client
	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	a.emitProgress(ctx, 0.3, "Sending request")
	start := time.Now()
	resp, err := httpClient.Do(req)
	latency := time.Since(start)

	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	a.emitProgress(ctx, 0.6, fmt.Sprintf("Got %d in %dms", resp.StatusCode, latency.Milliseconds()))

	// Read response body (limit to 64KB)
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	// Collect response headers
	respHeaders := make(map[string]string)
	for k := range resp.Header {
		respHeaders[k] = resp.Header.Get(k)
	}

	data := map[string]interface{}{
		"method":           method,
		"url":              url,
		"status_code":      resp.StatusCode,
		"latency_ms":       latency.Milliseconds(),
		"response_headers": respHeaders,
		"response_size":    len(respBody),
		"content_type":     resp.Header.Get("Content-Type"),
	}

	// Include truncated body
	bodyStr := string(respBody)
	if len(bodyStr) > 2000 {
		data["response_body"] = bodyStr[:2000] + "...(truncated)"
	} else {
		data["response_body"] = bodyStr
	}

	// Check expected status
	if expectStatus > 0 && resp.StatusCode != expectStatus {
		data["status_match"] = false
		data["error"] = fmt.Sprintf("expected status %d, got %d", expectStatus, resp.StatusCode)
	} else if expectStatus > 0 {
		data["status_match"] = true
	}

	// Use LLM to analyze response if available
	if a.deps.LLM != nil && a.deps.LLM.Available() {
		a.emitProgress(ctx, 0.8, "Analyzing response with AI")
		truncBody := bodyStr
		if len(truncBody) > 2000 {
			truncBody = truncBody[:2000]
		}
		llmResp, err := a.deps.LLM.Complete(ctx,
			"You are an API testing expert. Analyze this API response and report any issues, anomalies, or concerns in 2-3 sentences.",
			fmt.Sprintf("Request: %s %s\nStatus: %d\nHeaders: %v\nBody (truncated):\n%s", method, url, resp.StatusCode, respHeaders, truncBody),
		)
		if err == nil {
			data["ai_analysis"] = llmResp.Content
		}
	}

	a.emitProgress(ctx, 1.0, "API probe complete")
	data["next_agent"] = "SecurityScanner"

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}
