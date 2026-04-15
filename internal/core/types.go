package core

import (
	"context"
	"time"
)

// AgentStatus represents the current state of an agent.
type AgentStatus string

const (
	AgentStatusIdle     AgentStatus = "idle"
	AgentStatusRunning  AgentStatus = "running"
	AgentStatusSuccess  AgentStatus = "success"
	AgentStatusFailed   AgentStatus = "failed"
	AgentStatusWaiting  AgentStatus = "waiting"
	AgentStatusKilled   AgentStatus = "killed"
)

// ActionRisk classifies actions into a three-tier risk model inspired by
// production-grade agentic architectures. Every job should declare its risk
// level so the supervisor can enforce approval gates for destructive actions.
type ActionRisk string

const (
	// RiskReadOnly — read-only, no side effects (queries, health checks, scans).
	RiskReadOnly ActionRisk = "read_only"
	// RiskMutating — creates/modifies resources but is reversible (create issue, deploy, update config).
	RiskMutating ActionRisk = "mutating"
	// RiskDestructive — irreversible or high-blast-radius (delete resources, drop tables, force-push).
	RiskDestructive ActionRisk = "destructive"
)

// ApprovalStatus tracks whether a destructive job has been approved.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
)

// ApprovalRequest is emitted when a destructive job needs human confirmation.
type ApprovalRequest struct {
	ID          string                 `json:"id"`
	JobID       string                 `json:"job_id"`
	AgentName   string                 `json:"agent_name"`
	TaskType    string                 `json:"task_type"`
	RiskLevel   ActionRisk             `json:"risk_level"`
	Description string                 `json:"description"`
	Params      map[string]interface{} `json:"params"`
	Status      ApprovalStatus         `json:"status"`
	RequestedAt time.Time              `json:"requested_at"`
	ResolvedAt  time.Time              `json:"resolved_at,omitempty"`
	ResolvedBy  string                 `json:"resolved_by,omitempty"`
}

// Agent is the interface all agents must implement.
type Agent interface {
	// Name returns the unique agent name.
	Name() string
	// Description returns a human-readable description.
	Description() string
	// Execute runs the agent's task with the given job.
	Execute(ctx context.Context, job *Job) (*Result, error)
	// Status returns the agent's current status.
	Status() AgentStatus
	// Capabilities lists what this agent can do.
	Capabilities() []string
}

// Job represents a unit of work dispatched to an agent.
type Job struct {
	ID            string                 `json:"id"`
	InvestigationID string              `json:"investigation_id"`
	AgentName     string                 `json:"agent_name"`
	TaskType      string                 `json:"task_type"`
	Params        map[string]interface{} `json:"params"`
	Environment   string                 `json:"environment"`
	Priority      int                    `json:"priority"`
	CreatedAt     time.Time              `json:"created_at"`
	DependsOn     []string               `json:"depends_on,omitempty"` // job IDs
	Timeout       time.Duration          `json:"timeout,omitempty"`       // per-job timeout; 0 = use default
	MaxRetries    int                    `json:"max_retries,omitempty"`   // max retry attempts; 0 = use default
	RetryCount    int                    `json:"retry_count"`             // current attempt number
	RiskLevel     ActionRisk             `json:"risk_level,omitempty"`    // three-tier risk classification
	ApprovalID    string                 `json:"approval_id,omitempty"`   // set when awaiting/approved
}

// Result is the output produced by an agent after executing a job.
type Result struct {
	ID            string                 `json:"id"`
	JobID         string                 `json:"job_id"`
	AgentName     string                 `json:"agent_name"`
	Status        AgentStatus            `json:"status"`
	Data          map[string]interface{} `json:"data"`
	Artifacts     []Artifact             `json:"artifacts,omitempty"`
	Error         string                 `json:"error,omitempty"`
	StartedAt     time.Time              `json:"started_at"`
	CompletedAt   time.Time              `json:"completed_at"`
	RetryCount    int                    `json:"retry_count,omitempty"`
	TimedOut      bool                   `json:"timed_out,omitempty"`
}

// Artifact represents a file or data output from an agent.
type Artifact struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // "screenshot", "log", "report", "metric"
	Path     string `json:"path"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
}

// Investigation is the top-level orchestration unit.
type Investigation struct {
	ID          string                 `json:"id"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Status      InvestigationStatus    `json:"status"`
	Environment string                 `json:"environment"`
	Jobs        []*Job                 `json:"jobs"`
	Results     []*Result              `json:"results"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// InvestigationStatus represents the state of an investigation.
type InvestigationStatus string

const (
	InvestigationPending    InvestigationStatus = "pending"
	InvestigationRunning    InvestigationStatus = "running"
	InvestigationCompleted  InvestigationStatus = "completed"
	InvestigationFailed     InvestigationStatus = "failed"
	InvestigationCancelled  InvestigationStatus = "cancelled"
)

// Skill represents a reusable agent capability.
type Skill struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	AgentName   string            `json:"agent_name"`
	Version     string            `json:"version"`
	Inputs      []SkillInput      `json:"inputs"`
	Outputs     []SkillOutput     `json:"outputs"`
	Config      map[string]interface{} `json:"config"`
}

// SkillInput defines an input parameter for a skill.
type SkillInput struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // "string", "secret", "file", "number", "boolean"
	Required bool   `json:"required"`
	Ref      string `json:"ref,omitempty"` // vault reference like "vault:staging-db"
}

// SkillOutput defines an output from a skill.
type SkillOutput struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// CredentialType enumerates credential types.
type CredentialType string

const (
	CredAPIKey           CredentialType = "api_key"
	CredUsernamePassword CredentialType = "username_password"
	CredToken            CredentialType = "token"
	CredCertificate      CredentialType = "certificate"
	CredKubeconfig       CredentialType = "kubeconfig"
	CredConnectionString CredentialType = "connection_string"
)

// Credential represents a stored credential entry.
type Credential struct {
	Name         string            `json:"name"`
	Type         CredentialType    `json:"type"`
	Environment  string            `json:"environment"` // "staging", "prod"
	Description  string            `json:"description"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
	// Value is never serialized to JSON
}

// TestCase represents an E2E test case in the mind map.
type TestCase struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Category    string      `json:"category"` // "auth", "api", "ui", "integration"
	Steps       []TestStep  `json:"steps"`
	Tags        []string    `json:"tags"`
	Status      string      `json:"status"` // "pending", "running", "passed", "failed"
	Children    []*TestCase `json:"children,omitempty"` // for mind map tree
	Auth        *TestAuth   `json:"auth,omitempty"`     // SSO/auth strategy for this test
	AuthUserRef string      `json:"auth_user,omitempty"` // name of AuthUser profile from suite.Auth.Users
	// API-specific metadata (from OpenAPI/Swagger discovery)
	Parameters  []map[string]interface{} `json:"parameters,omitempty"`  // endpoint parameters
	RequestBody interface{}              `json:"request_body,omitempty"` // body schema + example
}

// TestStep is a single step in a test case.
type TestStep struct {
	Order       int    `json:"order"`
	Action      string `json:"action"`
	Expected    string `json:"expected"`
	AgentName   string `json:"agent_name"` // which agent handles this
	Status      string `json:"status"`
	// HTTP request details (populated for API test steps)
	Method      string                 `json:"method,omitempty"`
	URL         string                 `json:"url,omitempty"`
	Headers     map[string]string      `json:"headers,omitempty"`
	Payload     interface{}            `json:"payload,omitempty"`
	QueryParams map[string]string      `json:"query_params,omitempty"`
}

// TestAuth defines how to authenticate before running a test case.
// This handles SSO-protected UIs where tests need a valid session/token.
type TestAuth struct {
	// Strategy: "oidc" (use configured OIDC provider), "basic" (username/password),
	// "bearer" (use stored token), "cookie" (inject cookie), "none" (no auth)
	Strategy      string `json:"strategy"`
	// Provider name for OIDC: "entra", "keycloak", "generic"
	Provider      string `json:"provider,omitempty"`
	// Scopes to request from the OIDC provider
	Scopes        string `json:"scopes,omitempty"`
	// CredentialRef references a vault entry (for basic auth or stored tokens)
	CredentialRef string `json:"credential_ref,omitempty"`
	// TokenInjection: how to inject the token into requests
	// "header" (Authorization: Bearer), "cookie" (set cookie), "storage" (localStorage for Playwright)
	TokenInjection string `json:"token_injection,omitempty"`
	// CookieName when TokenInjection is "cookie"
	CookieName    string `json:"cookie_name,omitempty"`
	// CookieDomain for the injected cookie
	CookieDomain  string `json:"cookie_domain,omitempty"`
	// Users holds named auth profiles for multi-user test scenarios.
	// If populated, each test case can specify which user to authenticate as.
	Users         []AuthUser `json:"users,omitempty"`
	// DefaultUser is the user profile name used when a test case has no explicit auth_user set.
	DefaultUser   string     `json:"default_user,omitempty"`
}

// AuthUser defines a named user auth profile within a test suite.
type AuthUser struct {
	// Name is a human-friendly label (e.g. "admin", "viewer", "service-account").
	Name          string `json:"name"`
	// Strategy per user: "oidc", "bearer", "basic", "apikey"
	Strategy      string `json:"strategy"`
	// Provider for OIDC users
	Provider      string `json:"provider,omitempty"`
	// Scopes for OIDC users
	Scopes        string `json:"scopes,omitempty"`
	// CredentialRef for basic/bearer (vault key)
	CredentialRef string `json:"credential_ref,omitempty"`
	// Token is the static token/key value (for bearer/basic/apikey)
	Token         string `json:"token,omitempty"`
	// Description is optional context about this user's role
	Description   string `json:"description,omitempty"`
}

// TestSuite groups multiple test cases into an ordered sequence.
// Lifecycle suites (e.g. Create→Get→Update→Get→Delete) are built from discovered APIs.
type TestSuite struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Category    string     `json:"category"` // "api_lifecycle", "api", "ui", "e2e", "custom"
	Source      string     `json:"source"`   // "openapi", "swagger", "manual", "ui_discovery"
	Tags        []string   `json:"tags"`
	Cases       []TestCase `json:"cases"`
	Auth        *TestAuth  `json:"auth,omitempty"`
	BaseURL     string     `json:"base_url,omitempty"`
	SpecURL     string     `json:"spec_url,omitempty"`
	// K8s log capture settings
	K8sCluster   string `json:"k8s_cluster,omitempty"`
	K8sNamespace string `json:"k8s_namespace,omitempty"`
	K8sPod       string `json:"k8s_pod,omitempty"`
	// Metadata
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Status    string `json:"status"` // "draft", "ready", "running", "passed", "failed"
}

// TestSuiteRun captures one execution of a test suite (including pod logs).
type TestSuiteRun struct {
	ID           string                   `json:"id"`
	SuiteID      string                   `json:"suite_id"`
	SuiteName    string                   `json:"suite_name"`
	WorkflowRunID string                  `json:"workflow_run_id,omitempty"` // linked workflow run
	Status       string                   `json:"status"` // "running", "passed", "failed"
	CaseResults  []TestCaseResult         `json:"case_results"`
	PodLogs      string                   `json:"pod_logs,omitempty"` // captured K8s logs
	StartedAt    string                   `json:"started_at"`
	CompletedAt  string                   `json:"completed_at"`
	DurationMs   int64                    `json:"duration_ms"`
}

// TestCaseResult captures the result of one test case within a suite run.
type TestCaseResult struct {
	CaseID     string `json:"case_id"`
	CaseTitle  string `json:"case_title"`
	Status     string `json:"status"` // "passed", "failed", "skipped"
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}
