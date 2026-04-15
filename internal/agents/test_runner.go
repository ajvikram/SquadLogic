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

// TestRunner executes HTTP-based acceptance tests (with LLM-assisted validation).
type TestRunner struct {
	BaseAgent
}

// NewTestRunner creates a TestRunner agent.
func NewTestRunner(eventBus *core.EventBus, deps *Deps) *TestRunner {
	return &TestRunner{
		BaseAgent: NewBaseAgent(
			"TestRunner",
			"Executes HTTP acceptance tests with optional AI-assisted validation",
			[]string{"http_test", "ui_check", "acceptance_test", "smoke_test"},
			eventBus,
			deps,
		),
	}
}

func (t *TestRunner) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	t.setStatus(core.AgentStatusRunning)
	defer t.setStatus(core.AgentStatusIdle)

	testURL, _ := job.Params["url"].(string)
	method, _ := job.Params["method"].(string)
	body, _ := job.Params["body"].(string)
	expectStatus := 0
	if es, ok := job.Params["expect_status"].(float64); ok {
		expectStatus = int(es)
	}
	expectContains, _ := job.Params["expect_contains"].(string)
	testName, _ := job.Params["test_name"].(string)

	if testURL == "" {
		return nil, fmt.Errorf("TestRunner requires 'url' parameter")
	}
	if method == "" {
		method = "GET"
	}
	if testName == "" {
		testName = fmt.Sprintf("%s %s", method, testURL)
	}

	t.emitProgress(ctx, 0.1, fmt.Sprintf("Running test: %s", testName))

	// Resolve SSO/auth if configured
	auth, authErr := resolveTestAuth(ctx, t.deps, job.Params)
	if authErr != nil {
		t.emitProgress(ctx, 0.15, "SSO auth warning: "+authErr.Error())
	}

	// Build request
	var reqBody io.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), testURL, reqBody)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	applyAuthToRequest(req, auth)

	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	t.emitProgress(ctx, 0.3, "Sending request")
	start := time.Now()
	resp, err := httpClient.Do(req)
	latency := time.Since(start)
	if err != nil {
		return nil, fmt.Errorf("test request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	respStr := string(respBody)

	t.emitProgress(ctx, 0.6, fmt.Sprintf("Got %d in %dms", resp.StatusCode, latency.Milliseconds()))

	passed := true
	var failures []string

	// Validate status code
	if expectStatus > 0 && resp.StatusCode != expectStatus {
		passed = false
		failures = append(failures, fmt.Sprintf("expected status %d, got %d", expectStatus, resp.StatusCode))
	}

	// Validate body contains
	if expectContains != "" && !strings.Contains(respStr, expectContains) {
		passed = false
		failures = append(failures, fmt.Sprintf("response body does not contain: %s", expectContains))
	}

	data := map[string]interface{}{
		"test_name":   testName,
		"test_url":    testURL,
		"method":      method,
		"passed":      passed,
		"status_code": resp.StatusCode,
		"latency_ms":  latency.Milliseconds(),
		"failures":    failures,
	}

	// Truncated body for reference
	if len(respStr) > 1000 {
		data["response_preview"] = respStr[:1000] + "..."
	} else {
		data["response_preview"] = respStr
	}

	// AI analysis of test result
	if t.deps.LLM != nil && t.deps.LLM.Available() && !passed {
		t.emitProgress(ctx, 0.8, "AI analyzing test failure")
		llmResp, err := t.deps.LLM.Complete(ctx,
			"You are a QA engineer. Analyze this test failure and suggest likely causes in 2-3 sentences.",
			fmt.Sprintf("Test: %s\nURL: %s %s\nExpected status: %d, Got: %d\nFailures: %v\nResponse preview:\n%s",
				testName, method, testURL, expectStatus, resp.StatusCode, failures, data["response_preview"]),
		)
		if err == nil {
			data["ai_analysis"] = llmResp.Content
		}
	}

	t.emitProgress(ctx, 1.0, "Test execution complete")
	data["next_agent"] = "APIProbe"

	status := core.AgentStatusSuccess
	if !passed {
		status = core.AgentStatusFailed
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: status,
		Data:   data,
	}, nil
}
