package workflow

// BuiltinWorkflows returns all built-in workflow templates.
func BuiltinWorkflows() []*Definition {
	return []*Definition{
		e2eFullWorkflow(),
		uiE2EWorkflow(),
		uiRegressionWorkflow(),
		apiTestWorkflow(),
		smokeTestWorkflow(),
		securityAuditWorkflow(),
		k8sHealthWorkflow(),
		dbVerifyWorkflow(),
	}
}

// --- E2E Full Workflow ---
// Checks environment health → runs API tests → checks pod logs → verifies DB state → runs security scan → creates issue on failure.
func e2eFullWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-e2e-full",
		Name:        "E2E Full Workflow",
		Description: "Full end-to-end test: UI load → API tests → log analysis → DB verification → security scan. Creates a ticket on failure.",
		Category:    "e2e",
		Params: map[string]ParamDef{
			"target_url":     {Label: "Target URL", Type: "string", Required: true, Placeholder: "https://app.example.com"},
			"expect_title":   {Label: "Expected Page Title", Type: "string", Default: "", Placeholder: "My App - Dashboard"},
			"expect_content": {Label: "Expected Content Text", Type: "string", Default: "", Placeholder: "Welcome"},
			"namespace":      {Label: "K8s Namespace", Type: "string", Default: "default", Placeholder: "default"},
			"db_query":       {Label: "DB Verification Query", Type: "string", Default: "", Placeholder: "SELECT count(*) FROM users WHERE active = true"},
			"db_conn":        {Label: "Database Connection", Type: "string", Default: "", Placeholder: "vault:staging-db-dsn or connection name"},
		},
		Steps: []Step{
			{
				ID: "ui_load", Name: "UI Page Load Test", Agent: "UITester", TaskType: "ui_test",
				Params:    map[string]interface{}{"action": "page_load", "url": "{{target_url}}", "expect_title": "{{expect_title}}", "expect_content": "{{expect_content}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "ui_accessibility", Name: "Accessibility Check", Agent: "UITester", TaskType: "ui_test",
				Params:    map[string]interface{}{"action": "accessibility_check", "url": "{{target_url}}"},
				Condition: CondPrevSuccess,
				OnFailure: "continue",
			},
			{
				ID: "env_check", Name: "Environment Health Check", Agent: "EnvManager", TaskType: "health_check",
				Params:    map[string]interface{}{"target": "{{target_url}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "api_test", Name: "API Smoke Test", Agent: "TestRunner", TaskType: "http_test",
				Params:        map[string]interface{}{"url": "{{target_url}}", "method": "GET", "test_name": "E2E API Health"},
				Condition:     CondPrevSuccess,
				OnFailure:     "continue",
			},
			{
				ID: "api_probe", Name: "API Deep Probe", Agent: "APIProbe", TaskType: "http_request",
				Params:    map[string]interface{}{"url": "{{target_url}}", "method": "GET"},
				Condition: CondPrevSuccess,
				OnFailure: "continue",
			},
			{
				ID: "log_check", Name: "Pod Log Analysis", Agent: "OpsGuard", TaskType: "k8s_logs",
				Params:    map[string]interface{}{"action": "logs", "namespace": "{{namespace}}", "tail_lines": 200},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "pod_status", Name: "Pod Status Check", Agent: "OpsGuard", TaskType: "pod_status",
				Params:    map[string]interface{}{"action": "pod_status", "namespace": "{{namespace}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "db_verify", Name: "Database Verification", Agent: "DataTrace", TaskType: "sql_query",
				Params:    map[string]interface{}{"action": "query", "query": "{{db_query}}", "connection_ref": "{{db_conn}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "security", Name: "Security Scan", Agent: "SecurityScanner", TaskType: "check_secrets",
				Params:    map[string]interface{}{"url": "{{target_url}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "metrics", Name: "Metrics Check", Agent: "MetricsCollector", TaskType: "prometheus_query",
				Params:    map[string]interface{}{"action": "query", "query": "up"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "create_ticket", Name: "Create Issue (on failure)", Agent: "TaskMaster", TaskType: "create_issue",
				Params:    map[string]interface{}{"action": "create_issue", "platform": "github", "title": "E2E Workflow Failed", "labels": "e2e,automated"},
				Condition: CondPrevFailed,
				OnFailure: "continue",
			},
		},
	}
}

// --- API Test Workflow ---
// Quick API validation: hit endpoint → check response → validate security headers.
func apiTestWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-api-test",
		Name:        "API Test Workflow",
		Description: "Test an API endpoint: HTTP request → response validation → security header check.",
		Category:    "api",
		Params: map[string]ParamDef{
			"url":           {Label: "API URL", Type: "string", Required: true, Placeholder: "https://api.example.com/v1/health"},
			"method":        {Label: "Method", Type: "select", Default: "GET", Options: []string{"GET", "POST", "PUT", "DELETE", "PATCH"}},
			"body":          {Label: "Request Body (JSON)", Type: "string", Default: "", Placeholder: `{"key": "value"}`},
			"expect_status": {Label: "Expected Status", Type: "number", Default: "200"},
		},
		Steps: []Step{
			{
				ID: "request", Name: "API Request", Agent: "APIProbe", TaskType: "http_request",
				Params:    map[string]interface{}{"url": "{{url}}", "method": "{{method}}", "body": "{{body}}", "expect_status": "{{expect_status}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "validate", Name: "Response Validation", Agent: "TestRunner", TaskType: "http_test",
				Params:    map[string]interface{}{"url": "{{url}}", "method": "{{method}}", "body": "{{body}}", "expect_status": "{{expect_status}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "security", Name: "Security Headers", Agent: "SecurityScanner", TaskType: "check_csp",
				Params:    map[string]interface{}{"url": "{{url}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
		},
	}
}

// --- Smoke Test Workflow ---
// Fast environment readiness check.
func smokeTestWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-smoke",
		Name:        "Smoke Test",
		Description: "Quick smoke test: environment health → API ping → pod status.",
		Category:    "smoke",
		Params: map[string]ParamDef{
			"target_url": {Label: "Target URL", Type: "string", Required: true, Placeholder: "https://api.example.com"},
			"namespace":  {Label: "K8s Namespace", Type: "string", Default: "default"},
		},
		Steps: []Step{
			{
				ID: "health", Name: "Health Check", Agent: "EnvManager", TaskType: "health_check",
				Params:    map[string]interface{}{"target": "{{target_url}}"},
				Condition: CondAlways,
			},
			{
				ID: "api_ping", Name: "API Ping", Agent: "TestRunner", TaskType: "smoke_test",
				Params:    map[string]interface{}{"url": "{{target_url}}", "method": "GET", "test_name": "Smoke Ping"},
				Condition: CondPrevSuccess,
			},
			{
				ID: "pods", Name: "Pod Status", Agent: "OpsGuard", TaskType: "pod_status",
				Params:    map[string]interface{}{"action": "pod_status", "namespace": "{{namespace}}"},
				Condition: CondAlways,
			},
		},
	}
}

// --- Security Audit Workflow ---
func securityAuditWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-security-audit",
		Name:        "Security Audit",
		Description: "Full security audit: header scan → TLS check → secret scan → create ticket for findings.",
		Category:    "security",
		Params: map[string]ParamDef{
			"url": {Label: "Target URL", Type: "string", Required: true, Placeholder: "https://app.example.com"},
		},
		Steps: []Step{
			{
				ID: "scan", Name: "Security Scan", Agent: "SecurityScanner", TaskType: "check_secrets",
				Params:    map[string]interface{}{"url": "{{url}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "ticket", Name: "Create Issue", Agent: "TaskMaster", TaskType: "create_issue",
				Params:    map[string]interface{}{"action": "create_issue", "platform": "github", "title": "Security Audit Findings", "labels": "security,automated"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
		},
	}
}

// --- K8s Health Workflow ---
func k8sHealthWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-k8s-health",
		Name:        "Kubernetes Health Check",
		Description: "Check K8s cluster: pod status → events → deployments → log analysis.",
		Category:    "e2e",
		Params: map[string]ParamDef{
			"namespace": {Label: "Namespace", Type: "string", Default: "default", Required: true},
			"pod":       {Label: "Pod Name (for logs)", Type: "string", Default: "", Placeholder: "my-app-pod-xyz"},
		},
		Steps: []Step{
			{
				ID: "pods", Name: "Pod Status", Agent: "OpsGuard", TaskType: "pod_status",
				Params:    map[string]interface{}{"action": "pod_status", "namespace": "{{namespace}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "events", Name: "Cluster Events", Agent: "OpsGuard", TaskType: "event_watch",
				Params:    map[string]interface{}{"action": "events", "namespace": "{{namespace}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "deployments", Name: "Deployments", Agent: "OpsGuard", TaskType: "deployment_health",
				Params:    map[string]interface{}{"action": "deployments", "namespace": "{{namespace}}"},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "logs", Name: "Pod Logs", Agent: "OpsGuard", TaskType: "k8s_logs",
				Params:    map[string]interface{}{"action": "logs", "namespace": "{{namespace}}", "pod": "{{pod}}", "tail_lines": 200},
				Condition: CondAlways,
				OnFailure: "continue",
			},
		},
	}
}

// --- UI E2E Workflow ---
// Full UI testing flow: load page → check elements → accessibility → check backend logs → verify DB state → create ticket on failure.
func uiE2EWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-ui-e2e",
		Name:        "UI End-to-End Test",
		Description: "Complete UI test flow: load page → verify elements → accessibility audit → check K8s logs for errors → verify database state → create ticket on failure.",
		Category:    "e2e",
		Params: map[string]ParamDef{
			"url":            {Label: "Page URL", Type: "string", Required: true, Placeholder: "https://app.example.com/dashboard"},
			"expect_title":   {Label: "Expected Page Title", Type: "string", Default: "", Placeholder: "Dashboard - MyApp"},
			"expect_content": {Label: "Expected Content", Type: "string", Default: "", Placeholder: "Welcome back"},
			"check_elements": {Label: "Elements to Find (comma-separated)", Type: "string", Default: "", Placeholder: "nav,footer,Login,Submit"},
			"namespace":      {Label: "K8s Namespace", Type: "string", Default: "default"},
			"db_conn":        {Label: "DB Connection", Type: "string", Default: "", Placeholder: "vault:staging-db-dsn"},
			"db_query":       {Label: "DB Verification Query", Type: "string", Default: "", Placeholder: "SELECT count(*) FROM page_views WHERE path = '/dashboard'"},
		},
		Steps: []Step{
			{
				ID: "page_load", Name: "Page Load & Validation", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "page_load", "url": "{{url}}",
					"expect_title": "{{expect_title}}", "expect_content": "{{expect_content}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
				PassData:  map[string]string{"status_code": "prev_status_code", "latency_ms": "prev_latency_ms"},
			},
			{
				ID: "elements", Name: "Element Verification", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "element_check", "url": "{{url}}",
					"search_text": "{{check_elements}}",
				},
				Condition: CondPrevSuccess,
				OnFailure: "continue",
			},
			{
				ID: "accessibility", Name: "Accessibility Audit", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "accessibility_check", "url": "{{url}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "screenshot", Name: "Capture Screenshot", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "screenshot", "url": "{{url}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "log_check", Name: "Backend Log Analysis", Agent: "OpsGuard", TaskType: "k8s_logs",
				Params: map[string]interface{}{
					"action": "logs", "namespace": "{{namespace}}", "tail_lines": 200,
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "pod_check", Name: "Pod Health Check", Agent: "OpsGuard", TaskType: "pod_status",
				Params: map[string]interface{}{
					"action": "pod_status", "namespace": "{{namespace}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "db_verify", Name: "Database Verification", Agent: "DataTrace", TaskType: "sql_query",
				Params: map[string]interface{}{
					"action": "query", "query": "{{db_query}}", "connection_ref": "{{db_conn}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "security_headers", Name: "Security Headers Check", Agent: "SecurityScanner", TaskType: "check_csp",
				Params: map[string]interface{}{
					"url": "{{url}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "ticket", Name: "Create Issue (on failure)", Agent: "TaskMaster", TaskType: "create_issue",
				Params: map[string]interface{}{
					"action": "create_issue", "platform": "github",
					"title": "UI E2E Test Failed: {{url}}", "labels": "ui-test,e2e,automated",
				},
				Condition: CondPrevFailed,
				OnFailure: "continue",
			},
		},
	}
}

// --- UI Regression Workflow ---
// Run Playwright tests against a URL, then verify backend stability.
func uiRegressionWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-ui-regression",
		Name:        "UI Regression Test",
		Description: "Run Playwright browser tests → check accessibility → verify backend logs and DB are stable after user interactions.",
		Category:    "ui",
		Params: map[string]ParamDef{
			"url":          {Label: "App URL", Type: "string", Required: true, Placeholder: "https://app.example.com"},
			"playwright_script": {Label: "Playwright Test Script (JS)", Type: "string", Default: "", Placeholder: "const { chromium } = require('playwright'); ..."},
			"expect_title": {Label: "Expected Title", Type: "string", Default: ""},
			"namespace":    {Label: "K8s Namespace", Type: "string", Default: "default"},
			"db_conn":      {Label: "DB Connection", Type: "string", Default: ""},
			"db_query":     {Label: "Post-Test DB Query", Type: "string", Default: "", Placeholder: "SELECT count(*) FROM audit_log WHERE action = 'login'"},
		},
		Steps: []Step{
			{
				ID: "playwright", Name: "Run Playwright Tests", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "playwright_test", "url": "{{url}}",
					"script": "{{playwright_script}}", "expect_title": "{{expect_title}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "screenshot", Name: "Post-Test Screenshot", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "screenshot", "url": "{{url}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "accessibility", Name: "Accessibility Check", Agent: "UITester", TaskType: "ui_test",
				Params: map[string]interface{}{
					"action": "accessibility_check", "url": "{{url}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "backend_logs", Name: "Backend Logs After Test", Agent: "OpsGuard", TaskType: "k8s_logs",
				Params: map[string]interface{}{
					"action": "logs", "namespace": "{{namespace}}", "tail_lines": 300,
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "db_verify", Name: "Post-Test DB Verification", Agent: "DataTrace", TaskType: "sql_query",
				Params: map[string]interface{}{
					"action": "query", "query": "{{db_query}}", "connection_ref": "{{db_conn}}",
				},
				Condition: CondAlways,
				OnFailure: "continue",
			},
			{
				ID: "ticket", Name: "Create Issue (on failure)", Agent: "TaskMaster", TaskType: "create_issue",
				Params: map[string]interface{}{
					"action": "create_issue", "platform": "github",
					"title": "UI Regression Failed: {{url}}", "labels": "ui-regression,automated",
				},
				Condition: CondPrevFailed,
				OnFailure: "continue",
			},
		},
	}
}

// --- DB Verify Workflow ---
func dbVerifyWorkflow() *Definition {
	return &Definition{
		ID:          "builtin-db-verify",
		Name:        "Database Verification",
		Description: "Verify database state: connection test → list tables → run verification query.",
		Category:    "api",
		Params: map[string]ParamDef{
			"connection":  {Label: "Connection Ref", Type: "string", Required: true, Placeholder: "vault:staging-db-dsn"},
			"query":       {Label: "Verification Query", Type: "string", Default: "", Placeholder: "SELECT count(*) FROM orders WHERE status = 'pending'"},
		},
		Steps: []Step{
			{
				ID: "ping", Name: "Connection Test", Agent: "DataTrace", TaskType: "sql_query",
				Params:    map[string]interface{}{"action": "ping", "connection_ref": "{{connection}}"},
				Condition: CondAlways,
			},
			{
				ID: "tables", Name: "List Tables", Agent: "DataTrace", TaskType: "sql_query",
				Params:    map[string]interface{}{"action": "tables", "connection_ref": "{{connection}}"},
				Condition: CondPrevSuccess,
				OnFailure: "continue",
			},
			{
				ID: "verify", Name: "Run Query", Agent: "DataTrace", TaskType: "sql_query",
				Params:    map[string]interface{}{"action": "query", "query": "{{query}}", "connection_ref": "{{connection}}"},
				Condition: CondPrevSuccess,
			},
		},
	}
}
