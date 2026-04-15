package main

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goos "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ledongthuc/pdf"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/squadlogic/squadlogic/internal/agents"
	"github.com/squadlogic/squadlogic/internal/chat"
	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/confluence"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/dbdrivers"
	"github.com/squadlogic/squadlogic/internal/discovery"
	"github.com/squadlogic/squadlogic/internal/docgen"
	"github.com/squadlogic/squadlogic/internal/engine"
	"github.com/squadlogic/squadlogic/internal/gitclient"

	"github.com/squadlogic/squadlogic/internal/jira"
	"github.com/squadlogic/squadlogic/internal/k8sai"
	"github.com/squadlogic/squadlogic/internal/kubectl"
	"github.com/squadlogic/squadlogic/internal/llm"
	"github.com/squadlogic/squadlogic/internal/media"
	"github.com/squadlogic/squadlogic/internal/notifications"
	"github.com/squadlogic/squadlogic/internal/security"
	"github.com/squadlogic/squadlogic/internal/skills"
	"github.com/squadlogic/squadlogic/internal/store"
	"github.com/squadlogic/squadlogic/internal/utils"
	"github.com/squadlogic/squadlogic/internal/workflow"
	ws "github.com/squadlogic/squadlogic/internal/workspace"
)

// Version information — update these on each release.
const (
	AppVersionStr = "0.9.4"
	AppName       = "SquadLogic"
	AppBuildDate  = "2026-04-06"
)

// GetAppVersion returns version info for the frontend.
func (a *App) GetAppVersion() map[string]string {
	return map[string]string{
		"version": AppVersionStr,
		"name":    AppName,
		"build":   AppBuildDate,
	}
}

// App is the main application struct exposed to the Wails frontend.
type App struct {
	ctx            context.Context
	cfg            *config.Config
	eventBus       *core.EventBus
	supervisor     *engine.Supervisor
	credStore      *security.CredentialStore
	certManager    *security.CertManager
	authMiddleware *security.AuthMiddleware
	tokenCache     *security.TokenCache
	skillRegistry  *skills.Registry
	skillExecutor  *skills.Executor
	auditLog       *utils.AuditLog
	httpClient     *utils.HTTPClient
	llmClient      *llm.Client
	llmMu          sync.Mutex // serializes per-request LLM client swaps for named profiles
	mediaClient    *media.Client
	mediaClientMu  sync.Mutex // guards mediaClient swaps
	recordingCmd   *exec.Cmd
	recordingFile  string
	k8sAI          *k8sai.Service
	kubectlRunner  *kubectl.Runner            // primary (backward compat)
	k8sRunners     map[string]*kubectl.Runner // multi-cluster: name → Runner
	workflowRunner *workflow.Runner
	daemon         *engine.Daemon
	dataStore      *store.Store

	jiraClients    map[string]*jira.Client
	confluClients  map[string]*confluence.Client
	gitClients     map[string]*gitclient.Client
	discoveryMgr   *discovery.Manager
	chatMgr        *chat.Manager
	chatOrch       *chat.Orchestrator
	chatCancelFn   context.CancelFunc // cancels the active chat send
	chatCancelMu   sync.Mutex         // guards chatCancelFn
	notifier       *notifications.Notifier
	workspaceMgr   *ws.Manager
}

// NewApp creates the application.
func NewApp() *App {
	return &App{}
}

// startup is called when the app starts (desktop mode via Wails).
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.initCore(ctx)

	// Forward all events to frontend via Wails runtime events
	a.eventBus.SubscribeAll(func(event *core.Event) {
		runtime.EventsEmit(a.ctx, "squad:event", event)
	})

	// Chat emitter uses Wails runtime
	a.initChat(func(eventName string, data ...interface{}) {
		runtime.EventsEmit(a.ctx, eventName, data...)
	})
}

// StartupHeadless initializes the app without Wails (for CLI and server modes).
func (a *App) StartupHeadless(ctx context.Context) {
	a.ctx = ctx
	a.initCore(ctx)

	// Log events to stdout in headless mode
	a.eventBus.SubscribeAll(func(event *core.Event) {
		log.Printf("[event] %s from=%s target=%s", event.Type, event.Source, event.Target)
	})

	// Chat emitter — no-op in headless mode
	a.initChat(func(eventName string, data ...interface{}) {})
}

// initCore does all non-UI initialization shared between desktop and headless modes.
func (a *App) initCore(ctx context.Context) {
	t0 := time.Now()
	logStep := func(label string) {
		log.Printf("[startup] %-30s %s (total %s)", label, time.Since(t0).Round(time.Millisecond), time.Since(t0).Round(time.Millisecond))
	}

	// Load config
	cfg := config.DefaultConfig()
	configPath := filepath.Join(cfg.DataDir, "config.json")
	if loaded, err := config.Load(configPath); err == nil {
		cfg = loaded
	}
	a.cfg = cfg
	logStep("config loaded")

	// Apply proxy from config to environment so all HTTP clients pick it up
	if cfg.Proxy.URL != "" {
		if os.Getenv("HTTPS_PROXY") == "" {
			os.Setenv("HTTPS_PROXY", cfg.Proxy.URL)
		}
		if os.Getenv("HTTP_PROXY") == "" {
			os.Setenv("HTTP_PROXY", cfg.Proxy.URL)
		}
	}

	// Initialize event bus
	a.eventBus = core.NewEventBus()
	logStep("event bus ready")

	// Notification webhooks
	a.notifier = notifications.NewNotifier(notifications.Config{
		WebhookURL:  cfg.Notifications.WebhookURL,
		WebhookType: cfg.Notifications.WebhookType,
		Enabled:     cfg.Notifications.Enabled,
	})
	a.eventBus.SubscribeAll(func(event *core.Event) {
		switch event.Type {
		case core.EventInvestigationDone:
			a.notifier.Send(a.ctx, notifications.Payload{
				EventType: "investigation.completed",
				Title:     fmt.Sprintf("Investigation %s completed", event.Data["investigation_id"]),
				Status:    "success",
				Details:   event.Data,
			})
		case core.EventInvestigationFail:
			a.notifier.Send(a.ctx, notifications.Payload{
				EventType: "investigation.failed",
				Title:     fmt.Sprintf("Investigation %s failed", event.Data["investigation_id"]),
				Status:    "failed",
				Details:   event.Data,
			})
		case core.EventType("workflow.completed"):
			a.notifier.Send(a.ctx, notifications.Payload{
				EventType: "workflow.completed",
				Title:     fmt.Sprintf("Workflow %s completed", event.Data["workflow_name"]),
				Status:    "success",
				DurationMs: func() int64 {
					if v, ok := event.Data["duration_ms"].(int64); ok {
						return v
					}
					return 0
				}(),
				Details: event.Data,
			})
		case core.EventType("workflow.failed"):
			a.notifier.Send(a.ctx, notifications.Payload{
				EventType: "workflow.failed",
				Title:     fmt.Sprintf("Workflow %s failed", event.Data["workflow_name"]),
				Status:    "failed",
				DurationMs: func() int64 {
					if v, ok := event.Data["duration_ms"].(int64); ok {
						return v
					}
					return 0
				}(),
				Details: event.Data,
			})
		}
	})

	logStep("notifier + event hooks")

	// Token cache
	a.tokenCache = security.NewTokenCache(filepath.Join(cfg.DataDir, "tokens.json"))

	// Credential store — master key from OS keychain (macOS Keychain / Windows Credential Manager)
	// Falls back to disk-based key, then derived key. Always succeeds.
	masterKey := security.GetOrCreateMasterKey(cfg.DataDir)
	credStore, err := security.NewCredentialStore(
		filepath.Join(cfg.DataDir, "vault"),
		masterKey,
		a.eventBus,
	)
	if err != nil {
		log.Printf("[app] primary credential store init failed: %v — retrying with derived key", err)
		// Retry with a guaranteed 32-byte derived key so credentials always work
		fallbackKey := security.DeriveKey("squadlogic-default-key")
		credStore, err = security.NewCredentialStore(
			filepath.Join(cfg.DataDir, "vault"),
			fallbackKey,
			a.eventBus,
		)
		if err != nil {
			log.Printf("[app] credential store fallback also failed: %v", err)
		}
	}
	a.credStore = credStore
	logStep("credential store")

	// Cert manager
	certMgr, _ := security.NewCertManager(filepath.Join(cfg.DataDir, "certs"))
	a.certManager = certMgr

	// Auth middleware
	a.authMiddleware = security.NewAuthMiddleware(cfg.Auth.DefaultProvider, credStore, certMgr)

	// Register OIDC providers
	if cfg.Auth.Entra != nil {
		entra := security.NewEntraProvider(
			cfg.Auth.Entra.TenantID,
			cfg.Auth.Entra.ClientID,
			cfg.Auth.Entra.RedirectURI,
			cfg.Auth.Entra.Scopes,
			a.tokenCache,
		)
		a.authMiddleware.RegisterOIDCProvider(entra)
	}

	if cfg.Auth.KeyCloak != nil {
		kc := security.NewKeyCloakProvider(
			cfg.Auth.KeyCloak.ServerURL,
			cfg.Auth.KeyCloak.Realm,
			cfg.Auth.KeyCloak.ClientID,
			cfg.Auth.KeyCloak.RedirectURI,
			cfg.Auth.KeyCloak.Scopes,
			a.tokenCache,
		)
		a.authMiddleware.RegisterOIDCProvider(kc)
	}

	logStep("auth middleware + OIDC")

	// HTTP client
	a.httpClient = utils.NewHTTPClient(a.authMiddleware, certMgr)

	// Audit log
	a.auditLog, _ = utils.NewAuditLog(filepath.Join(cfg.DataDir, "audit"), a.eventBus)

	// Initialize external clients in parallel (each is independent)
	var initWg sync.WaitGroup
	initWg.Add(4)
	go func() {
		defer initWg.Done()
		a.kubectlRunner = kubectl.NewRunner(cfg.Kubernetes)
		a.k8sRunners = a.freshK8sRunners()
	}()
	go func() {
		defer initWg.Done()
		a.jiraClients = a.freshJiraClients()
	}()
	go func() {
		defer initWg.Done()
		a.confluClients = a.freshConfluenceClients()
	}()
	go func() {
		defer initWg.Done()
		a.gitClients = a.freshGitHubClients()
	}()
	initWg.Wait()
	logStep("external clients (k8s/jira/gh/conflu)")

	// LLM client
	apiKey := ""
	if cfg.LLM.APIKeyRef != "" && a.credStore != nil {
		ref := cfg.LLM.APIKeyRef
		if strings.HasPrefix(ref, "vault:") {
			ref = strings.TrimPrefix(ref, "vault:")
		}
		if val, err := a.credStore.Get(ref, "startup"); err == nil {
			apiKey = string(val)
		}
	}
	a.llmClient = llm.NewClient(cfg.LLM, apiKey)
	logStep("LLM client")

	// Media client (STT / TTS / image / video generation)
	a.mediaClient = a.buildMediaClient()

	logStep("media client")

	// K8s AI service
	a.k8sAI = k8sai.New(a.llmClient)

	// Skills platform
	a.skillRegistry = skills.NewRegistry()
	secretResolver := skills.NewSecretResolver(credStore)
	a.skillExecutor = skills.NewExecutor(a.skillRegistry, secretResolver, a.eventBus)

	// Local file store for persistent data (workflows, skills, payloads, runs)
	dataStore, err := store.New(cfg.DataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to init data store at %s: %v\n", cfg.DataDir, err)
	}
	a.dataStore = dataStore

	// Discovery manager — restores cached metadata from disk
	discMgr, err := discovery.NewManager(cfg.DataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to init discovery manager: %v\n", err)
	}
	a.discoveryMgr = discMgr
	logStep("store + discovery + skills")

	// Workspace manager — workflow workspaces with import/export/git support
	wsMgr, err := ws.NewManager(cfg.DataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to init workspace manager: %v\n", err)
	}
	a.workspaceMgr = wsMgr

	// Attach store to skills registry (loads persisted skills from disk)
	if a.dataStore != nil {
		a.skillRegistry.SetStore(a.dataStore)
	}

	// Supervisor with agents
	a.supervisor = engine.NewSupervisor(a.eventBus, 4)
	a.supervisor.SetTimeoutConfig(
		a.cfg.Agents.DefaultTimeoutSec,
		a.cfg.Agents.DefaultMaxRetries,
		a.cfg.Agents.AgentTimeouts,
	)
	// Wire audit hook so supervisor logs approvals and kills
	if a.auditLog != nil {
		a.supervisor.AuditFunc = a.auditLog.Log
	}
	a.registerAgents()
	a.supervisor.Start(ctx)
	logStep("supervisor + agents")

	// Background daemon scheduler (proactive recurring tasks)
	a.daemon = engine.NewDaemon(a.supervisor, a.eventBus)
	a.daemon.Start(ctx)

	// Workflow runner with built-in templates
	a.workflowRunner = workflow.NewRunner(a.supervisor, a.eventBus)

	// Attach store to workflow runner (loads persisted custom workflows from disk)
	if a.dataStore != nil {
		a.workflowRunner.SetStore(a.dataStore)
	}

	// Attach skill registry so workflow steps can reference saved skills
	if a.skillRegistry != nil {
		a.workflowRunner.SetSkillRegistry(a.skillRegistry)
	}
	logStep("initCore COMPLETE")
}

// initChat sets up the chat system with the given event emitter function.
func (a *App) initChat(emitFn func(eventName string, data ...interface{})) {
	// Chat system
	if a.dataStore != nil {
		a.chatMgr = chat.NewManager(a.dataStore)
	}
	a.chatOrch = chat.NewOrchestrator(chat.OrchestratorDeps{
		LLM:        a.llmClient,
		Config:     a.cfg,
		Kubectl:    a.kubectlRunner,
		K8sMap:     a.k8sRunners,
		JiraMap:    a.jiraClients,
		ConfluMap:  a.confluClients,
		GitHubMap:  a.gitClients,
		CredStore:  a.credStore,
		Manager:    a.chatMgr,
		EmitFn:     emitFn,
		DBQueryFn:  a.chatDBQuery,
		DBSchemaFn: a.chatDBSchema,
		Media:      a.mediaClient,
	})
}

func (a *App) registerAgents() {
	eb := a.eventBus
	deps := &agents.Deps{
		Config:    a.cfg,
		CredStore: a.credStore,
		AuthMW:    a.authMiddleware,
		HTTP:      a.httpClient,
		LLM:       a.llmClient,
		Kubectl:   a.kubectlRunner,
		JiraMap:   a.jiraClients,
		ConfluMap: a.confluClients,
		GitHubMap: a.gitClients,
		Store:     a.dataStore,
	}
	ac := a.cfg.Agents
	if ac.TestRunner {
		a.supervisor.RegisterAgent(agents.NewTestRunner(eb, deps))
	}
	if ac.OpsGuard {
		a.supervisor.RegisterAgent(agents.NewOpsGuard(eb, deps))
	}
	if ac.DataTrace {
		a.supervisor.RegisterAgent(agents.NewDataTrace(eb, deps))
	}
	if ac.TaskMaster {
		a.supervisor.RegisterAgent(agents.NewTaskMaster(eb, deps))
	}
	if ac.SkillBuilder {
		a.supervisor.RegisterAgent(agents.NewSkillBuilder(eb, deps))
	}
	if ac.EnvManager {
		a.supervisor.RegisterAgent(agents.NewEnvManager(eb, deps))
	}
	if ac.APIProbe {
		a.supervisor.RegisterAgent(agents.NewAPIProbe(eb, deps))
	}
	if ac.MetricsCollector {
		a.supervisor.RegisterAgent(agents.NewMetricsCollector(eb, deps))
	}
	if ac.SecurityScanner {
		a.supervisor.RegisterAgent(agents.NewSecurityScanner(eb, deps))
	}
	if ac.UITester {
		a.supervisor.RegisterAgent(agents.NewUITester(eb, deps))
	}
	if ac.DiffAnalyzer {
		a.supervisor.RegisterAgent(agents.NewDiffAnalyzer(eb, deps))
	}
	if ac.NotifyAgent {
		a.supervisor.RegisterAgent(agents.NewNotifyAgent(eb, deps))
	}
	if ac.PerformanceProfiler {
		a.supervisor.RegisterAgent(agents.NewPerformanceProfiler(eb, deps))
	}
	// Discovery agents — always enabled
	a.supervisor.RegisterAgent(agents.NewUIDiscovery(eb, deps))
	a.supervisor.RegisterAgent(agents.NewAPIDiscovery(eb, deps))
}

// --- Frontend-exposed methods ---

// GetFlowGraph returns the current agent flow graph for real-time visualization.
func (a *App) GetFlowGraph() *core.FlowGraph {
	return a.eventBus.FlowGraph()
}

// GetEvents returns recent events, optionally filtered by type.
func (a *App) GetEvents(eventType string, limit int) []*core.Event {
	if limit <= 0 {
		limit = 100
	}
	return a.eventBus.History(core.EventType(eventType), limit)
}

// ListAgents returns all registered agents and their statuses.
func (a *App) ListAgents() []map[string]interface{} {
	agentList := a.supervisor.ListAgents()
	result := make([]map[string]interface{}, len(agentList))
	for i, ag := range agentList {
		result[i] = map[string]interface{}{
			"name":         ag.Name(),
			"description":  ag.Description(),
			"status":       string(ag.Status()),
			"capabilities": ag.Capabilities(),
		}
	}
	return result
}

// StartInvestigation begins a new investigation.
func (a *App) StartInvestigation(title, description, environment string, jobDefs []map[string]interface{}) map[string]interface{} {
	jobs := make([]*core.Job, len(jobDefs))
	for i, jd := range jobDefs {
		params := make(map[string]interface{})
		if p, ok := jd["params"].(map[string]interface{}); ok {
			params = p
		}
		agentName, _ := jd["agent"].(string)
		taskType, _ := jd["task_type"].(string)
		riskLevel := core.RiskReadOnly
		if rl, ok := jd["risk_level"].(string); ok {
			switch core.ActionRisk(rl) {
			case core.RiskMutating:
				riskLevel = core.RiskMutating
			case core.RiskDestructive:
				riskLevel = core.RiskDestructive
			}
		}

		jobs[i] = &core.Job{
			ID:          uuid.New().String(),
			AgentName:   agentName,
			TaskType:    taskType,
			Params:      params,
			Environment: environment,
			RiskLevel:   riskLevel,
		}
	}

	inv := a.supervisor.StartInvestigation(title, description, environment, jobs)
	return map[string]interface{}{
		"id":         inv.ID,
		"title":      inv.Title,
		"status":     string(inv.Status),
		"job_count":  len(inv.Jobs),
		"created_at": inv.CreatedAt.Format(time.RFC3339),
	}
}

// ListInvestigations returns all investigations.
func (a *App) ListInvestigations() []map[string]interface{} {
	invs := a.supervisor.StateManager().ListInvestigations()
	result := make([]map[string]interface{}, len(invs))
	for i, inv := range invs {
		result[i] = map[string]interface{}{
			"id":           inv.ID,
			"title":        inv.Title,
			"status":       string(inv.Status),
			"environment":  inv.Environment,
			"job_count":    len(inv.Jobs),
			"result_count": len(inv.Results),
			"created_at":   inv.CreatedAt.Format(time.RFC3339),
		}
	}
	return result
}

// --- Credential Management ---

// ListCredentials returns all credential metadata (never values).
func (a *App) ListCredentials() []core.Credential {
	if a.credStore == nil {
		return nil
	}
	return a.credStore.List()
}

// AddCredential stores a new credential.
func (a *App) AddCredential(name, credType, env, description, value string) error {
	if a.credStore == nil {
		return fmt.Errorf("credential store not initialized")
	}
	return a.credStore.Set(name, core.CredentialType(credType), env, description, []byte(value))
}

// DeleteCredential removes a credential.
func (a *App) DeleteCredential(name string) error {
	if a.credStore == nil {
		return fmt.Errorf("credential store not initialized")
	}
	return a.credStore.Delete(name)
}

// --- Skills ---

// ListSkills returns all registered skills.
func (a *App) ListSkills() []*core.Skill {
	return a.skillRegistry.List()
}

// --- Test Case Mind Map ---

// GetTestCaseMindMap returns a hierarchical test case structure for the mind map view.
func (a *App) GetTestCaseMindMap() *core.TestCase {
	return &core.TestCase{
		ID:       "root",
		Title:    "SquadLogic E2E Test Suite",
		Category: "root",
		Children: []*core.TestCase{
			{
				ID:       "auth",
				Title:    "Authentication Tests",
				Category: "auth",
				Children: []*core.TestCase{
					{ID: "auth-oidc-entra", Title: "Entra OIDC Login Flow", Category: "auth",
						Steps: []core.TestStep{
							{Order: 1, Action: "Navigate to login page", Expected: "Login page loads", AgentName: "TestRunner"},
							{Order: 2, Action: "Click SSO login (Entra)", Expected: "Redirect to Microsoft login", AgentName: "TestRunner"},
							{Order: 3, Action: "Complete authentication", Expected: "Redirect back with token", AgentName: "TestRunner"},
							{Order: 4, Action: "Verify JWT not in URL", Expected: "Token in cookie/header only", AgentName: "SecurityScanner"},
							{Order: 5, Action: "Validate CORS headers", Expected: "Restrictive CORS policy", AgentName: "SecurityScanner"},
						},
					},
					{ID: "auth-oidc-keycloak", Title: "Keycloak OIDC Login Flow", Category: "auth",
						Steps: []core.TestStep{
							{Order: 1, Action: "Navigate to login page", Expected: "Login page loads", AgentName: "TestRunner"},
							{Order: 2, Action: "Click SSO login (Keycloak)", Expected: "Redirect to Keycloak", AgentName: "TestRunner"},
							{Order: 3, Action: "Complete authentication", Expected: "Redirect back with token", AgentName: "TestRunner"},
						},
					},
					{ID: "auth-basic", Title: "Basic Auth API Access", Category: "auth",
						Steps: []core.TestStep{
							{Order: 1, Action: "Send request with basic auth", Expected: "200 OK response", AgentName: "APIProbe"},
							{Order: 2, Action: "Send request without auth", Expected: "401 Unauthorized", AgentName: "APIProbe"},
						},
					},
				},
			},
			{
				ID:       "api",
				Title:    "API Tests",
				Category: "api",
				Children: []*core.TestCase{
					{ID: "api-rest-crud", Title: "REST CRUD Operations", Category: "api",
						Steps: []core.TestStep{
							{Order: 1, Action: "POST create resource", Expected: "201 Created", AgentName: "APIProbe"},
							{Order: 2, Action: "GET retrieve resource", Expected: "200 with data", AgentName: "APIProbe"},
							{Order: 3, Action: "PUT update resource", Expected: "200 Updated", AgentName: "APIProbe"},
							{Order: 4, Action: "DELETE resource", Expected: "204 No Content", AgentName: "APIProbe"},
							{Order: 5, Action: "Verify DB state", Expected: "DB reflects changes", AgentName: "DataTrace"},
						},
					},
					{ID: "api-latency", Title: "API Latency Check", Category: "api",
						Steps: []core.TestStep{
							{Order: 1, Action: "Measure response time", Expected: "Under SLA", AgentName: "APIProbe"},
							{Order: 2, Action: "Collect backend metrics", Expected: "Metrics captured", AgentName: "MetricsCollector"},
						},
					},
				},
			},
			{
				ID:       "ui",
				Title:    "UI Tests",
				Category: "ui",
				Children: []*core.TestCase{
					{ID: "ui-navigation", Title: "Page Navigation", Category: "ui",
						Steps: []core.TestStep{
							{Order: 1, Action: "Load app", Expected: "Dashboard renders", AgentName: "TestRunner"},
							{Order: 2, Action: "Navigate pages", Expected: "All pages load", AgentName: "TestRunner"},
						},
					},
					{ID: "ui-forms", Title: "Form Submission", Category: "ui",
						Steps: []core.TestStep{
							{Order: 1, Action: "Fill and submit form", Expected: "Success response", AgentName: "TestRunner"},
							{Order: 2, Action: "Verify DB record", Expected: "Data persisted", AgentName: "DataTrace"},
						},
					},
				},
			},
			{
				ID:       "infra",
				Title:    "Infrastructure Tests",
				Category: "infrastructure",
				Children: []*core.TestCase{
					{ID: "infra-health", Title: "Environment Health", Category: "infrastructure",
						Steps: []core.TestStep{
							{Order: 1, Action: "Check env readiness", Expected: "Services healthy", AgentName: "EnvManager"},
							{Order: 2, Action: "Verify pods", Expected: "All running", AgentName: "OpsGuard"},
							{Order: 3, Action: "Check metrics", Expected: "Within thresholds", AgentName: "MetricsCollector"},
						},
					},
				},
			},
			{
				ID:       "security",
				Title:    "Security Tests",
				Category: "security",
				Children: []*core.TestCase{
					{ID: "sec-headers", Title: "Security Headers", Category: "security",
						Steps: []core.TestStep{
							{Order: 1, Action: "Check CSP", Expected: "CSP present", AgentName: "SecurityScanner"},
							{Order: 2, Action: "Check CORS", Expected: "Restrictive", AgentName: "SecurityScanner"},
							{Order: 3, Action: "Verify TLS", Expected: "TLS 1.2+", AgentName: "SecurityScanner"},
						},
					},
				},
			},
			{
				ID:       "e2e-flow",
				Title:    "End-to-End Full Workflow",
				Category: "e2e",
				Steps: []core.TestStep{
					{Order: 1, Action: "EnvManager: Health check", Expected: "Environment ready", AgentName: "EnvManager"},
					{Order: 2, Action: "TestRunner: UI tests", Expected: "Tests pass", AgentName: "TestRunner"},
					{Order: 3, Action: "APIProbe: API validation", Expected: "APIs correct", AgentName: "APIProbe"},
					{Order: 4, Action: "OpsGuard: K8s check", Expected: "Cluster healthy", AgentName: "OpsGuard"},
					{Order: 5, Action: "DataTrace: Data verify", Expected: "Data consistent", AgentName: "DataTrace"},
					{Order: 6, Action: "MetricsCollector: Metrics", Expected: "Metrics OK", AgentName: "MetricsCollector"},
					{Order: 7, Action: "SecurityScanner: Scan", Expected: "No vulnerabilities", AgentName: "SecurityScanner"},
					{Order: 8, Action: "TaskMaster: Report", Expected: "Ticket created", AgentName: "TaskMaster"},
				},
			},
		},
	}
}

// GetAgentStatuses returns current status of all agents.
func (a *App) GetAgentStatuses() map[string]string {
	statuses := a.supervisor.StateManager().AllAgentStatuses()
	result := make(map[string]string, len(statuses))
	for k, v := range statuses {
		result[k] = string(v)
	}
	return result
}

// --- Approval Gate APIs (Human-in-the-Loop) ---

// GetPendingApprovals returns all destructive jobs waiting for human approval.
func (a *App) GetPendingApprovals() []core.ApprovalRequest {
	return a.supervisor.PendingApprovals()
}

// ApproveJob grants approval for a pending destructive job.
func (a *App) ApproveJob(approvalID, approvedBy string) error {
	return a.supervisor.ApproveJob(approvalID, approvedBy)
}

// RejectJob denies a pending destructive job.
func (a *App) RejectJob(approvalID, rejectedBy string) error {
	return a.supervisor.RejectJob(approvalID, rejectedBy)
}

// --- Kill Switch APIs ---

// KillInvestigation cancels all running and pending jobs for an investigation.
func (a *App) KillInvestigation(invID string) error {
	return a.supervisor.KillInvestigation(invID)
}

// KillJob cancels a specific running job immediately.
func (a *App) KillJob(jobID string) error {
	return a.supervisor.KillJob(jobID)
}

// --- Background Daemon APIs ---

// ListDaemonTasks returns all registered recurring tasks.
func (a *App) ListDaemonTasks() []*engine.DaemonTask {
	return a.daemon.ListTasks()
}

// AddDaemonTask registers a new recurring background task.
func (a *App) AddDaemonTask(name, agent, taskType string, params map[string]interface{}, intervalSec int) string {
	task := &engine.DaemonTask{
		Name:     name,
		Agent:    agent,
		TaskType: taskType,
		Params:   params,
		Interval: time.Duration(intervalSec) * time.Second,
		Enabled:  true,
	}
	a.daemon.RegisterTask(task)
	return task.ID
}

// RemoveDaemonTask removes a recurring task.
func (a *App) RemoveDaemonTask(taskID string) {
	a.daemon.RemoveTask(taskID)
}

// SetDaemonTaskEnabled enables or disables a recurring task.
func (a *App) SetDaemonTaskEnabled(taskID string, enabled bool) {
	a.daemon.SetTaskEnabled(taskID, enabled)
}

// SaveConfig persists the current config.
func (a *App) SaveConfig() error {
	return a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json"))
}

// GetConfig returns the current config.
func (a *App) GetConfig() *config.Config {
	return a.cfg
}

// UpdateConfig applies partial config updates from the UI and saves.
func (a *App) UpdateConfig(patch map[string]interface{}) error {
	// Storage path (data_dir)
	if v, ok := patch["data_dir"].(string); ok && v != "" {
		a.cfg.DataDir = v
	}
	// LLM settings
	if llm, ok := patch["llm"].(map[string]interface{}); ok {
		if v, ok := llm["provider"].(string); ok {
			a.cfg.LLM.Provider = v
		}
		if v, ok := llm["model"].(string); ok {
			a.cfg.LLM.Model = v
		}
		if v, ok := llm["base_url"].(string); ok {
			a.cfg.LLM.BaseURL = v
		}
		if v, ok := llm["api_key_ref"].(string); ok {
			a.cfg.LLM.APIKeyRef = v
		}
	}
	// Proxy settings
	if proxy, ok := patch["proxy"].(map[string]interface{}); ok {
		if v, ok := proxy["url"].(string); ok {
			a.cfg.Proxy.URL = v
		}
		if v, ok := proxy["insecure_skip_tls"].(bool); ok {
			a.cfg.Proxy.InsecureSkipTLS = v
		}
	}
	// Auth settings
	if auth, ok := patch["auth"].(map[string]interface{}); ok {
		if v, ok := auth["default_provider"].(string); ok {
			a.cfg.Auth.DefaultProvider = v
		}
		if entra, ok := auth["entra"].(map[string]interface{}); ok {
			if a.cfg.Auth.Entra == nil {
				a.cfg.Auth.Entra = &config.EntraConfig{}
			}
			if v, ok := entra["tenant_id"].(string); ok {
				a.cfg.Auth.Entra.TenantID = v
			}
			if v, ok := entra["client_id"].(string); ok {
				a.cfg.Auth.Entra.ClientID = v
			}
			if v, ok := entra["redirect_uri"].(string); ok {
				a.cfg.Auth.Entra.RedirectURI = v
			}
		}
		if kc, ok := auth["keycloak"].(map[string]interface{}); ok {
			if a.cfg.Auth.KeyCloak == nil {
				a.cfg.Auth.KeyCloak = &config.KeyCloakConfig{}
			}
			if v, ok := kc["server_url"].(string); ok {
				a.cfg.Auth.KeyCloak.ServerURL = v
			}
			if v, ok := kc["realm"].(string); ok {
				a.cfg.Auth.KeyCloak.Realm = v
			}
			if v, ok := kc["client_id"].(string); ok {
				a.cfg.Auth.KeyCloak.ClientID = v
			}
			if v, ok := kc["redirect_uri"].(string); ok {
				a.cfg.Auth.KeyCloak.RedirectURI = v
			}
		}
	}
	// Agent enable/disable
	if agents, ok := patch["agents"].(map[string]interface{}); ok {
		if v, ok := agents["test_runner"].(bool); ok {
			a.cfg.Agents.TestRunner = v
		}
		if v, ok := agents["ops_guard"].(bool); ok {
			a.cfg.Agents.OpsGuard = v
		}
		if v, ok := agents["data_trace"].(bool); ok {
			a.cfg.Agents.DataTrace = v
		}
		if v, ok := agents["task_master"].(bool); ok {
			a.cfg.Agents.TaskMaster = v
		}
		if v, ok := agents["skill_builder"].(bool); ok {
			a.cfg.Agents.SkillBuilder = v
		}
		if v, ok := agents["env_manager"].(bool); ok {
			a.cfg.Agents.EnvManager = v
		}
		if v, ok := agents["api_probe"].(bool); ok {
			a.cfg.Agents.APIProbe = v
		}
		if v, ok := agents["metrics_collector"].(bool); ok {
			a.cfg.Agents.MetricsCollector = v
		}
		if v, ok := agents["security_scanner"].(bool); ok {
			a.cfg.Agents.SecurityScanner = v
		}
	}
	// Environments
	if envs, ok := patch["environments"].([]interface{}); ok {
		a.cfg.Environments = nil
		for _, raw := range envs {
			if em, ok := raw.(map[string]interface{}); ok {
				env := config.EnvConfig{}
				if v, ok := em["name"].(string); ok {
					env.Name = v
				}
				if v, ok := em["description"].(string); ok {
					env.Description = v
				}
				if vars, ok := em["variables"].(map[string]interface{}); ok {
					env.Variables = make(map[string]string)
					for k, v := range vars {
						env.Variables[k], _ = v.(string)
					}
				}
				if creds, ok := em["credentials"].([]interface{}); ok {
					for _, c := range creds {
						if s, ok := c.(string); ok {
							env.Credentials = append(env.Credentials, s)
						}
					}
				}
				a.cfg.Environments = append(a.cfg.Environments, env)
			}
		}
	}

	// Kubernetes settings
	if k8s, ok := patch["kubernetes"].(map[string]interface{}); ok {
		if v, ok := k8s["kubeconfig_path"].(string); ok {
			a.cfg.Kubernetes.KubeconfigPath = v
		}
		if v, ok := k8s["context"].(string); ok {
			a.cfg.Kubernetes.Context = v
		}
		if v, ok := k8s["default_namespace"].(string); ok {
			a.cfg.Kubernetes.Namespace = v
		}
	}

	// Database connections
	if db, ok := patch["database"].(map[string]interface{}); ok {
		if conns, ok := db["connections"].([]interface{}); ok {
			a.cfg.Database.Connections = nil
			for _, raw := range conns {
				if cm, ok := raw.(map[string]interface{}); ok {
					c := config.DBConnection{}
					c.Name, _ = cm["name"].(string)
					c.Driver, _ = cm["driver"].(string)
					c.Host, _ = cm["host"].(string)
					if p, ok := cm["port"].(float64); ok {
						c.Port = int(p)
					}
					c.Username, _ = cm["username"].(string)
					c.PassRef, _ = cm["pass_ref"].(string)
					c.Database, _ = cm["database"].(string)
					c.SSLMode, _ = cm["ssl_mode"].(string)
					c.CAFile, _ = cm["ca_file"].(string)
					c.DSNRef, _ = cm["dsn_ref"].(string)
					c.FilePath, _ = cm["file_path"].(string)
					c.ReadOnly, _ = cm["read_only"].(bool)
					a.cfg.Database.Connections = append(a.cfg.Database.Connections, c)
				}
			}
		}
	}

	// Prometheus settings
	if prom, ok := patch["prometheus"].(map[string]interface{}); ok {
		if v, ok := prom["url"].(string); ok {
			a.cfg.Prometheus.URL = v
		}
		if v, ok := prom["api_key_ref"].(string); ok {
			a.cfg.Prometheus.APIKeyRef = v
		}
	}

	// Jira settings
	if jira, ok := patch["jira"].(map[string]interface{}); ok {
		if v, ok := jira["url"].(string); ok {
			a.cfg.Jira.URL = v
		}
		if v, ok := jira["project_key"].(string); ok {
			a.cfg.Jira.ProjectKey = v
		}
		if v, ok := jira["api_key_ref"].(string); ok {
			a.cfg.Jira.APIKeyRef = v
		}
		if v, ok := jira["username"].(string); ok {
			a.cfg.Jira.Username = v
		}
		if v, ok := jira["type"].(string); ok {
			a.cfg.Jira.Type = v
		}
		if v, ok := jira["auth_method"].(string); ok {
			a.cfg.Jira.AuthMethod = v
		}
	}

	// Confluence settings
	if conf, ok := patch["confluence"].(map[string]interface{}); ok {
		if v, ok := conf["url"].(string); ok {
			a.cfg.Confluence.URL = v
		}
		if v, ok := conf["space_key"].(string); ok {
			a.cfg.Confluence.SpaceKey = v
		}
	}

	// GitHub settings
	if gh, ok := patch["github"].(map[string]interface{}); ok {
		if v, ok := gh["api_url"].(string); ok {
			a.cfg.GitHub.APIURL = v
		}
		if v, ok := gh["repo"].(string); ok {
			a.cfg.GitHub.Repo = v
		}
		if v, ok := gh["pat_ref"].(string); ok {
			a.cfg.GitHub.PATRef = v
		}
	}

	// Docker settings
	if docker, ok := patch["docker"].(map[string]interface{}); ok {
		if v, ok := docker["host"].(string); ok {
			a.cfg.Docker.Host = v
		}
		if v, ok := docker["compose_file_path"].(string); ok {
			a.cfg.Docker.ComposeFilePath = v
		}
	}

	// Multi-instance arrays
	if instances, ok := patch["github_instances"].([]interface{}); ok {
		a.cfg.GitHubInstances = nil
		for _, raw := range instances {
			if m, ok := raw.(map[string]interface{}); ok {
				g := config.GitHubConfig{}
				g.Name, _ = m["name"].(string)
				g.APIURL, _ = m["api_url"].(string)
				g.Repo, _ = m["repo"].(string)
				g.PATRef, _ = m["pat_ref"].(string)
				a.cfg.GitHubInstances = append(a.cfg.GitHubInstances, g)
			}
		}
	}
	if instances, ok := patch["jira_instances"].([]interface{}); ok {
		a.cfg.JiraInstances = nil
		for _, raw := range instances {
			if m, ok := raw.(map[string]interface{}); ok {
				j := config.JiraConfig{}
				j.Name, _ = m["name"].(string)
				j.URL, _ = m["url"].(string)
				j.ProjectKey, _ = m["project_key"].(string)
				j.APIKeyRef, _ = m["api_key_ref"].(string)
				j.Username, _ = m["username"].(string)
				j.Type, _ = m["type"].(string)
				j.AuthMethod, _ = m["auth_method"].(string)
				a.cfg.JiraInstances = append(a.cfg.JiraInstances, j)
			}
		}
	}
	if instances, ok := patch["confluence_instances"].([]interface{}); ok {
		a.cfg.ConfluenceInstances = nil
		for _, raw := range instances {
			if m, ok := raw.(map[string]interface{}); ok {
				c := config.ConfluenceConfig{}
				c.Name, _ = m["name"].(string)
				c.URL, _ = m["url"].(string)
				c.SpaceKey, _ = m["space_key"].(string)
				c.Username, _ = m["username"].(string)
				c.APIKeyRef, _ = m["api_key_ref"].(string)
				c.JiraRef, _ = m["jira_ref"].(string)
				a.cfg.ConfluenceInstances = append(a.cfg.ConfluenceInstances, c)
			}
		}
	}

	// K8s multi-instance array
	if instances, ok := patch["k8s_instances"].([]interface{}); ok {
		a.cfg.K8sInstances = nil
		for _, raw := range instances {
			if m, ok := raw.(map[string]interface{}); ok {
				kc := config.KubernetesConfig{}
				kc.Name, _ = m["name"].(string)
				kc.KubeconfigPath, _ = m["kubeconfig_path"].(string)
				kc.Context, _ = m["context"].(string)
				kc.Namespace, _ = m["default_namespace"].(string)
				a.cfg.K8sInstances = append(a.cfg.K8sInstances, kc)
			}
		}
	}

	// Targets (service endpoints)
	if targets, ok := patch["targets"].(map[string]interface{}); ok {
		if services, ok := targets["services"].([]interface{}); ok {
			a.cfg.Targets.Services = nil
			for _, raw := range services {
				if sm, ok := raw.(map[string]interface{}); ok {
					svc := config.ServiceTarget{}
					svc.Name, _ = sm["name"].(string)
					svc.BaseURL, _ = sm["base_url"].(string)
					svc.HealthPath, _ = sm["health_path"].(string)
					a.cfg.Targets.Services = append(a.cfg.Targets.Services, svc)
				}
			}
		}
	}

	// Persona
	if v, ok := patch["persona"].(string); ok {
		a.cfg.Persona = v
	}

	// Reinitialize clients so Discover / chat picks up new settings without restart.
	if _, ok := patch["github"]; ok {
		a.gitClients = a.freshGitHubClients()
		if a.chatOrch != nil {
			a.chatOrch.SetGitHubMap(a.gitClients)
		}
	}
	if _, ok := patch["github_instances"]; ok {
		a.gitClients = a.freshGitHubClients()
		if a.chatOrch != nil {
			a.chatOrch.SetGitHubMap(a.gitClients)
		}
	}
	if _, ok := patch["jira"]; ok {
		a.jiraClients = a.freshJiraClients()
		if a.chatOrch != nil {
			a.chatOrch.SetJiraMap(a.jiraClients)
		}
	}
	if _, ok := patch["jira_instances"]; ok {
		a.jiraClients = a.freshJiraClients()
		if a.chatOrch != nil {
			a.chatOrch.SetJiraMap(a.jiraClients)
		}
	}
	if _, changed := patch["confluence"]; changed {
		a.confluClients = a.freshConfluenceClients()
		if a.chatOrch != nil {
			a.chatOrch.SetConfluenceMap(a.confluClients)
		}
	}
	if _, ok := patch["confluence_instances"]; ok {
		a.confluClients = a.freshConfluenceClients()
		if a.chatOrch != nil {
			a.chatOrch.SetConfluenceMap(a.confluClients)
		}
	}
	// Also rebuild confluence when jira creds change (shared auth).
	if _, ok := patch["jira"]; ok {
		if _, alreadyDone := patch["confluence"]; !alreadyDone {
			a.confluClients = a.freshConfluenceClients()
			if a.chatOrch != nil {
				a.chatOrch.SetConfluenceMap(a.confluClients)
			}
		}
	}

	// Reinitialize K8s runners on kubernetes or k8s_instances changes
	if _, ok := patch["kubernetes"]; ok {
		a.k8sRunners = a.freshK8sRunners()
		if a.chatOrch != nil {
			a.chatOrch.SetK8sMap(a.k8sRunners)
		}
	}
	if _, ok := patch["k8s_instances"]; ok {
		a.k8sRunners = a.freshK8sRunners()
		if a.chatOrch != nil {
			a.chatOrch.SetK8sMap(a.k8sRunners)
		}
	}

	// Notifications
	if notif, ok := patch["notifications"].(map[string]interface{}); ok {
		if v, ok := notif["webhook_url"].(string); ok {
			a.cfg.Notifications.WebhookURL = v
		}
		if v, ok := notif["webhook_type"].(string); ok {
			a.cfg.Notifications.WebhookType = v
		}
		if v, ok := notif["enabled"].(bool); ok {
			a.cfg.Notifications.Enabled = v
		}
		a.notifier.SetConfig(notifications.Config{
			WebhookURL:  a.cfg.Notifications.WebhookURL,
			WebhookType: a.cfg.Notifications.WebhookType,
			Enabled:     a.cfg.Notifications.Enabled,
		})
	}

	return a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json"))
}

// freshK8sRunners returns a map of named kubectl runners for all configured K8s clusters.
func (a *App) freshK8sRunners() map[string]*kubectl.Runner {
	m := make(map[string]*kubectl.Runner)
	for _, cfg := range a.cfg.AllK8sConfigs() {
		m[cfg.Name] = kubectl.NewRunner(cfg)
	}
	return m
}

// freshGitHubClients resolves credentials from the vault and returns a map of named GitHub clients.
func (a *App) freshGitHubClients() map[string]*gitclient.Client {
	m := make(map[string]*gitclient.Client)
	for _, cfg := range a.cfg.AllGitHubConfigs() {
		pat := ""
		if cfg.PATRef != "" && a.credStore != nil {
			ref := cfg.PATRef
			if strings.HasPrefix(ref, "vault:") {
				ref = strings.TrimPrefix(ref, "vault:")
			}
			if val, err := a.credStore.Get(ref, "discovery"); err == nil {
				pat = string(val)
			} else {
				fmt.Fprintf(os.Stderr, "[freshGitHubClients] vault lookup %q failed: %v\n", ref, err)
			}
		}
		fmt.Fprintf(os.Stderr, "[freshGitHubClients] name=%q apiURL=%q repo=%q tokenLen=%d\n", cfg.Name, cfg.APIURL, cfg.Repo, len(pat))
		m[cfg.Name] = gitclient.NewClient(cfg, pat)
	}
	return m
}

// freshJiraClients resolves credentials from the vault and returns a map of named Jira clients.
func (a *App) freshJiraClients() map[string]*jira.Client {
	m := make(map[string]*jira.Client)
	for _, cfg := range a.cfg.AllJiraConfigs() {
		token := ""
		if cfg.APIKeyRef != "" && a.credStore != nil {
			ref := cfg.APIKeyRef
			if strings.HasPrefix(ref, "vault:") {
				ref = strings.TrimPrefix(ref, "vault:")
			}
			if val, err := a.credStore.Get(ref, "discovery"); err == nil {
				token = string(val)
			} else {
				fmt.Fprintf(os.Stderr, "[freshJiraClients] vault lookup %q failed: %v\n", ref, err)
			}
		}
		fmt.Fprintf(os.Stderr, "[freshJiraClients] name=%q URL=%q user=%q tokenLen=%d\n", cfg.Name, cfg.URL, cfg.Username, len(token))
		m[cfg.Name] = jira.NewClient(cfg, token)
	}
	return m
}

// freshConfluenceClients resolves credentials from the vault and returns a map of named Confluence clients.
func (a *App) freshConfluenceClients() map[string]*confluence.Client {
	m := make(map[string]*confluence.Client)
	jiraConfigs := a.cfg.AllJiraConfigs()
	for _, cfg := range a.cfg.AllConfluenceConfigs() {
		// Resolve auth: use own credentials if provided, else fall back to referenced Jira instance
		username := cfg.Username
		token := ""
		jiraURL := ""

		if cfg.APIKeyRef != "" && a.credStore != nil {
			ref := cfg.APIKeyRef
			if strings.HasPrefix(ref, "vault:") {
				ref = strings.TrimPrefix(ref, "vault:")
			}
			if val, err := a.credStore.Get(ref, "discovery"); err == nil {
				token = string(val)
			}
		}

		// Fall back to Jira instance credentials if not provided
		if (username == "" || token == "") && len(jiraConfigs) > 0 {
			jiraRef := cfg.JiraRef
			var jc *config.JiraConfig
			for i := range jiraConfigs {
				if jiraRef != "" && jiraConfigs[i].Name == jiraRef {
					jc = &jiraConfigs[i]
					break
				}
			}
			if jc == nil {
				jc = &jiraConfigs[0] // default to first Jira
			}
			if username == "" {
				username = jc.Username
			}
			jiraURL = jc.URL
			if token == "" && jc.APIKeyRef != "" && a.credStore != nil {
				ref := jc.APIKeyRef
				if strings.HasPrefix(ref, "vault:") {
					ref = strings.TrimPrefix(ref, "vault:")
				}
				if val, err := a.credStore.Get(ref, "discovery"); err == nil {
					token = string(val)
				}
			}
		}

		fmt.Fprintf(os.Stderr, "[freshConfluenceClients] name=%q url=%q jiraURL=%q user=%q tokenLen=%d\n", cfg.Name, cfg.URL, jiraURL, username, len(token))
		m[cfg.Name] = confluence.NewClient(cfg.URL, jiraURL, username, token, cfg.SpaceKey)
	}
	return m
}

// IsFirstRun returns true if no config file has been saved yet.
func (a *App) IsFirstRun() bool {
	configPath := filepath.Join(a.cfg.DataDir, "config.json")
	_, err := os.Stat(configPath)
	return os.IsNotExist(err)
}

// --- Skill CRUD ---

// AddSkill creates a new skill in the registry.
func (a *App) AddSkill(name, description, agentName, version string, inputs []map[string]interface{}, config map[string]interface{}) error {
	skill := &core.Skill{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		AgentName:   agentName,
		Version:     version,
		Config:      config,
	}
	for _, inp := range inputs {
		si := core.SkillInput{}
		si.Name, _ = inp["name"].(string)
		si.Type, _ = inp["type"].(string)
		si.Required, _ = inp["required"].(bool)
		si.Ref, _ = inp["ref"].(string)
		skill.Inputs = append(skill.Inputs, si)
	}
	return a.skillRegistry.Register(skill)
}

// UpdateSkill updates an existing skill (uses registry Update for persistence).
func (a *App) UpdateSkill(id, name, description, agentName, version string, inputs []map[string]interface{}, cfg map[string]interface{}) error {
	skill := &core.Skill{
		ID:          id,
		Name:        name,
		Description: description,
		AgentName:   agentName,
		Version:     version,
		Config:      cfg,
	}
	for _, inp := range inputs {
		si := core.SkillInput{}
		si.Name, _ = inp["name"].(string)
		si.Type, _ = inp["type"].(string)
		si.Required, _ = inp["required"].(bool)
		si.Ref, _ = inp["ref"].(string)
		skill.Inputs = append(skill.Inputs, si)
	}
	return a.skillRegistry.Update(skill)
}

// DeleteSkill removes a skill from the registry.
func (a *App) DeleteSkill(id string) error {
	return a.skillRegistry.Remove(id)
}

// GenerateSkillWithAI uses the SkillBuilder agent + LLM to generate a skill definition from a natural-language description.
func (a *App) GenerateSkillWithAI(description, targetAgent string) (map[string]interface{}, error) {
	job := &core.Job{
		ID:        uuid.New().String(),
		AgentName: "SkillBuilder",
		TaskType:  "generate_skill",
		Params: map[string]interface{}{
			"action":     "generate_skill",
			"pattern":    description,
			"agent_name": targetAgent,
		},
	}

	agent, ok := a.supervisor.GetAgent("SkillBuilder")
	if !ok {
		return nil, fmt.Errorf("SkillBuilder agent is not enabled — turn it on in Settings > Agents")
	}

	result, err := agent.Execute(a.ctx, job)
	if err != nil {
		return nil, err
	}

	return result.Data, nil
}

// ExecuteSkill dispatches a skill to its assigned agent with the given inputs.
func (a *App) ExecuteSkill(skillID string, inputs map[string]interface{}, environment string) (map[string]interface{}, error) {
	skill, ok := a.skillRegistry.Get(skillID)
	if !ok {
		return nil, fmt.Errorf("skill %q not found", skillID)
	}

	// Resolve vault secrets via the executor
	resolved, err := a.skillExecutor.Execute(a.ctx, skillID, inputs)
	if err != nil {
		return nil, fmt.Errorf("resolve skill inputs: %w", err)
	}

	// Merge skill config into params
	for k, v := range skill.Config {
		if _, exists := resolved[k]; !exists {
			resolved[k] = v
		}
	}

	// Determine task type from config or default
	taskType, _ := skill.Config["task_type"].(string)
	if taskType == "" {
		taskType = "skill_exec"
	}

	// Dispatch to the skill's target agent
	agent, ok := a.supervisor.GetAgent(skill.AgentName)
	if !ok {
		return nil, fmt.Errorf("agent %q not available — enable it in Settings > Agents", skill.AgentName)
	}

	job := &core.Job{
		ID:          uuid.New().String(),
		AgentName:   skill.AgentName,
		TaskType:    taskType,
		Params:      resolved,
		Environment: environment,
	}

	result, err := agent.Execute(a.ctx, job)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"skill_id":   skillID,
		"skill_name": skill.Name,
		"agent":      skill.AgentName,
		"status":     string(result.Status),
		"data":       result.Data,
		"error":      result.Error,
	}, nil
}

// --- File/Folder pickers (native OS dialogs via Wails) ---

// PickFolder opens a native folder picker and returns the selected path.
func (a *App) PickFolder(title string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: title,
	})
}

// PickFile opens a native file picker and returns the selected path.
func (a *App) PickFile(title string, filters []map[string]interface{}) (string, error) {
	var fileFilters []runtime.FileFilter
	for _, f := range filters {
		ff := runtime.FileFilter{}
		ff.DisplayName, _ = f["display"].(string)
		ff.Pattern, _ = f["pattern"].(string)
		fileFilters = append(fileFilters, ff)
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   title,
		Filters: fileFilters,
	})
}

// SaveLLMAPIKey stores the LLM API key in the encrypted vault and updates config ref.
func (a *App) SaveLLMAPIKey(apiKey string) error {
	if a.credStore == nil {
		return fmt.Errorf("credential store not initialized")
	}
	if err := a.credStore.Set("llm-api-key", core.CredAPIKey, "", "LLM API Key (OpenAI/Azure)", []byte(apiKey)); err != nil {
		return err
	}
	a.cfg.LLM.APIKeyRef = "vault:llm-api-key"

	// Reinitialize LLM client with new key
	a.llmClient = llm.NewClient(a.cfg.LLM, apiKey)

	return a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json"))
}

// --- Named LLM Provider Profiles ---

// getProfileClient builds a transient LLM client for the named profile. Returns nil if not found.
func (a *App) getProfileClient(name string) *llm.Client {
	for _, p := range a.cfg.LLMProfiles {
		if p.Name == name {
			apiKey := ""
			if p.APIKeyRef != "" && a.credStore != nil {
				vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
				if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
					apiKey = string(val)
				}
			}
			c := llm.NewClient(config.LLMConfig{
				Provider: p.Provider,
				Model:    p.Model,
				BaseURL:  p.BaseURL,
			}, apiKey)

			return c
		}
	}
	return nil
}

// LLMGetProfiles returns all saved named LLM provider configurations.
func (a *App) LLMGetProfiles() []config.LLMProfile {
	if a.cfg.LLMProfiles == nil {
		return []config.LLMProfile{}
	}
	return a.cfg.LLMProfiles
}

// LLMSaveProfile creates or updates a named LLM provider profile.
// map keys: name, provider, model, base_url, api_key (plain text — stored in vault).
func (a *App) LLMSaveProfile(profile map[string]interface{}) error {
	if a.credStore == nil {
		return fmt.Errorf("credential store not initialized")
	}
	getString := func(k string) string {
		if v, ok := profile[k]; ok {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	name := getString("name")
	if name == "" {
		return fmt.Errorf("profile name is required")
	}
	provider := getString("provider")
	model := getString("model")
	baseURL := getString("base_url")
	apiKey := getString("api_key")

	// Sanitize name into a safe vault key.
	safeKey := "llm-profile-" + strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + 32 // to lower
		}
		return '-'
	}, name)

	var apiKeyRef string
	if apiKey != "" {
		if err := a.credStore.Set(safeKey, core.CredAPIKey, "", "LLM profile: "+name, []byte(apiKey)); err != nil {
			return fmt.Errorf("failed to store API key: %w", err)
		}
		apiKeyRef = "vault:" + safeKey
	}

	p := config.LLMProfile{
		Name:      name,
		Provider:  provider,
		Model:     model,
		BaseURL:   baseURL,
		APIKeyRef: apiKeyRef,
	}

	// Upsert by name.
	updated := false
	for i, existing := range a.cfg.LLMProfiles {
		if existing.Name == name {
			if apiKey == "" {
				p.APIKeyRef = existing.APIKeyRef // keep vault ref unchanged if no new key supplied
			}
			a.cfg.LLMProfiles[i] = p
			updated = true
			break
		}
	}
	if !updated {
		a.cfg.LLMProfiles = append(a.cfg.LLMProfiles, p)
	}
	return a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json"))
}

// LLMDeleteProfile removes a named profile from the list.
func (a *App) LLMDeleteProfile(name string) error {
	filtered := make([]config.LLMProfile, 0, len(a.cfg.LLMProfiles))
	for _, p := range a.cfg.LLMProfiles {
		if p.Name != name {
			filtered = append(filtered, p)
		}
	}
	a.cfg.LLMProfiles = filtered
	return a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json"))
}

// LLMTestProfile tests a provider connection and returns available models.
// map keys: provider, model, base_url, api_key (plain text — NOT saved to vault).
// Returns: {ok bool, models []map, latency_ms int, error string}.
func (a *App) LLMTestProfile(profile map[string]interface{}) (map[string]interface{}, error) {
	getString := func(k string) string {
		if v, ok := profile[k]; ok {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	provider := getString("provider")
	model := getString("model")
	baseURL := getString("base_url")
	apiKey := getString("api_key")

	// If no API key was supplied, resolve it from the vault via the saved profile name.
	if apiKey == "" {
		profileName := getString("profile_name")
		if profileName != "" && a.cfg != nil && a.credStore != nil {
			for _, p := range a.cfg.LLMProfiles {
				if p.Name == profileName && p.APIKeyRef != "" {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
					break
				}
			}
		}
	}


	testCfg := config.LLMConfig{Provider: provider, Model: model, BaseURL: baseURL}
	c := llm.NewClient(testCfg, apiKey)
	if !c.Available() {
		return map[string]interface{}{"ok": false, "error": "provider or API key missing"}, nil
	}

	start := time.Now()

	// Try fetching model list from provider's REST endpoint first.
	if fetchedModels := a.probeLLMModels(provider, baseURL, apiKey); len(fetchedModels) > 0 {
		return map[string]interface{}{
			"ok":         true,
			"latency_ms": int(time.Since(start).Milliseconds()),
			"models":     fetchedModels,
		}, nil
	}

	// Fallback: minimal chat-complete ping.
	_, err := c.Complete(a.ctx, "Reply with OK only.", "ping")
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return map[string]interface{}{"ok": false, "latency_ms": latency, "error": err.Error()}, nil
	}
	return map[string]interface{}{"ok": true, "latency_ms": latency, "models": []map[string]interface{}{}}, nil
}



// probeLLMModels queries the provider's model-listing REST endpoint.
func (a *App) probeLLMModels(provider, baseURL, apiKey string) []map[string]interface{} {
	var endpoint string
	switch provider {
	case "ollama":
		base := baseURL
		if base == "" {
			base = "http://localhost:11434"
		}
		endpoint = strings.TrimRight(base, "/") + "/api/tags"
	default: // openai, azure-openai, anthropic, custom
		base := baseURL
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		endpoint = strings.TrimRight(base, "/") + "/models"
	}

	req, err := http.NewRequestWithContext(a.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	hc := &http.Client{Timeout: 10 * time.Second}
	resp, err := hc.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return nil
	}
	defer resp.Body.Close()

	var raw map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil
	}

	var result []map[string]interface{}
	// OpenAI-compatible: {"data": [{"id": "gpt-4", ...}]}
	if data, ok := raw["data"].([]interface{}); ok {
		for _, item := range data {
			if m, ok := item.(map[string]interface{}); ok {
				if id, _ := m["id"].(string); id != "" {
					result = append(result, map[string]interface{}{"id": id, "name": id})
				}
			}
		}
	}
	// Ollama: {"models": [{"name": "llama3:latest", ...}]}
	if models, ok := raw["models"].([]interface{}); ok {
		for _, item := range models {
			if m, ok := item.(map[string]interface{}); ok {
				if name, _ := m["name"].(string); name != "" {
					result = append(result, map[string]interface{}{"id": name, "name": name})
				}
			}
		}
	}

	// Filter out non-chat models (TTS, STT, embedding, image, video, moderation).
	// Providers like CDOLab/LiteLLM expose model IDs like "azure-tts", "azure-embedding",
	// so we check both prefixes and substrings.
	nonChatTokens := []string{
		"tts", "whisper", "dall-e", "embedding", "moderation",
		"realtime", "transcri", "speech", "image-gen", "video-gen",
		"gpt-image",
	}
	chat := result[:0]
	for _, m := range result {
		id := strings.ToLower(m["id"].(string))
		skip := false
		for _, tok := range nonChatTokens {
			if strings.Contains(id, tok) {
				skip = true
				break
			}
		}
		if !skip {
			chat = append(chat, m)
		}
	}
	return chat
}

// --- Media (STT / TTS / Image / Video) ---

// buildMediaClient constructs a media.Client from the current config and vault.
func (a *App) buildMediaClient() *media.Client {
	if a.cfg == nil {
		return media.New(media.Config{}, nil)
	}
	mc := media.Config{
		STTProvider:    a.cfg.Media.STTProvider,
		STTModel:       a.cfg.Media.STTModel,
		STTAPIKeyRef:   a.cfg.Media.STTAPIKeyRef,
		STTBaseURL:     a.cfg.Media.STTBaseURL,
		TTSProvider:    a.cfg.Media.TTSProvider,
		TTSModel:       a.cfg.Media.TTSModel,
		TTSVoice:       a.cfg.Media.TTSVoice,
		TTSAPIKeyRef:   a.cfg.Media.TTSAPIKeyRef,
		TTSBaseURL:     a.cfg.Media.TTSBaseURL,
		ImageProvider:  a.cfg.Media.ImageProvider,
		ImageModel:     a.cfg.Media.ImageModel,
		ImageAPIKeyRef: a.cfg.Media.ImageAPIKeyRef,
		ImageBaseURL:   a.cfg.Media.ImageBaseURL,
		VideoProvider:  a.cfg.Media.VideoProvider,
		VideoModel:     a.cfg.Media.VideoModel,
		VideoAPIKeyRef: a.cfg.Media.VideoAPIKeyRef,
		VideoBaseURL:   a.cfg.Media.VideoBaseURL,
	}
	resolver := func(ref string) string {
		if ref == "" || a.credStore == nil {
			return ""
		}
		if strings.HasPrefix(ref, "vault:") {
			ref = strings.TrimPrefix(ref, "vault:")
		}
		if val, err := a.credStore.Get(ref, "media"); err == nil {
			return string(val)
		}
		return ""
	}
	return media.New(mc, resolver)
}

// MediaGetConfig returns the current media configuration (API keys are not returned).
func (a *App) MediaGetConfig() map[string]interface{} {
	m := a.cfg.Media
	return map[string]interface{}{
		"stt_provider":   m.STTProvider,
		"stt_model":      m.STTModel,
		"stt_base_url":   m.STTBaseURL,
		"tts_provider":   m.TTSProvider,
		"tts_model":      m.TTSModel,
		"tts_voice":      m.TTSVoice,
		"tts_base_url":   m.TTSBaseURL,
		"image_provider": m.ImageProvider,
		"image_model":    m.ImageModel,
		"image_base_url": m.ImageBaseURL,
		"video_provider": m.VideoProvider,
		"video_model":    m.VideoModel,
		"video_base_url": m.VideoBaseURL,
		// indicate whether keys are stored (without exposing values)
		"stt_key_set":   m.STTAPIKeyRef != "",
		"tts_key_set":   m.TTSAPIKeyRef != "",
		"image_key_set": m.ImageAPIKeyRef != "",
		"video_key_set": m.VideoAPIKeyRef != "",
	}
}

// MediaSaveConfig persists media provider settings.
// Accepted map keys: stt_provider, stt_model, stt_base_url, stt_api_key,
//
//	tts_provider, tts_model, tts_voice, tts_base_url, tts_api_key,
//	image_provider, image_model, image_base_url, image_api_key,
//	video_provider, video_model, video_base_url, video_api_key.
func (a *App) MediaSaveConfig(cfg map[string]interface{}) error {
	if a.credStore == nil {
		return fmt.Errorf("credential store not initialized")
	}
	gs := func(k string) string {
		if v, ok := cfg[k]; ok {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	storeKey := func(name, apiKey string) string {
		if apiKey == "" {
			return name // unchanged ref
		}
		vaultKey := "media-" + name
		_ = a.credStore.Set(vaultKey, core.CredAPIKey, "", "Media API Key: "+name, []byte(apiKey))
		return "vault:" + vaultKey
	}

	m := &a.cfg.Media
	if v := gs("stt_provider"); v != "" {
		m.STTProvider = v
	}
	if v := gs("stt_model"); v != "" {
		m.STTModel = v
	}
	if v := gs("stt_base_url"); v != "" {
		m.STTBaseURL = v
	}
	if v := gs("stt_api_key"); v != "" {
		m.STTAPIKeyRef = storeKey("stt", v)
	}

	if v := gs("tts_provider"); v != "" {
		m.TTSProvider = v
	}
	if v := gs("tts_model"); v != "" {
		m.TTSModel = v
	}
	if v := gs("tts_voice"); v != "" {
		m.TTSVoice = v
	}
	if v := gs("tts_base_url"); v != "" {
		m.TTSBaseURL = v
	}
	if v := gs("tts_api_key"); v != "" {
		m.TTSAPIKeyRef = storeKey("tts", v)
	}

	if v := gs("image_provider"); v != "" {
		m.ImageProvider = v
	}
	if v := gs("image_model"); v != "" {
		m.ImageModel = v
	}
	if v := gs("image_base_url"); v != "" {
		m.ImageBaseURL = v
	}
	if v := gs("image_api_key"); v != "" {
		m.ImageAPIKeyRef = storeKey("image", v)
	}

	if v := gs("video_provider"); v != "" {
		m.VideoProvider = v
	}
	if v := gs("video_model"); v != "" {
		m.VideoModel = v
	}
	if v := gs("video_base_url"); v != "" {
		m.VideoBaseURL = v
	}
	if v := gs("video_api_key"); v != "" {
		m.VideoAPIKeyRef = storeKey("video", v)
	}

	if err := a.cfg.Save(filepath.Join(a.cfg.DataDir, "config.json")); err != nil {
		return err
	}
	// Rebuild media client with new settings
	a.mediaClientMu.Lock()
	a.mediaClient = a.buildMediaClient()
	if a.chatOrch != nil {
		a.chatOrch.SetMediaClient(a.mediaClient)
	}
	a.mediaClientMu.Unlock()
	return nil
}

// MediaTranscribeAudio converts base64-encoded audio to text (Speech-to-Text).
// audioBase64: base64-encoded audio bytes. fileName: original file name. opts: model, profile_name (use LLM profile creds).
func (a *App) MediaTranscribeAudio(audioBase64, fileName string, opts map[string]interface{}) (string, error) {
	var cl *media.Client
	if profileName, _ := opts["profile_name"].(string); profileName != "" && a.cfg != nil {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == profileName {
				apiKey := ""
				if p.APIKeyRef != "" && a.credStore != nil {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
				}
				model := p.Model
				if mv, _ := opts["model"].(string); mv != "" {
					model = mv
				}
				if model == "" || !strings.Contains(strings.ToLower(model), "whisper") {
					model = "whisper-1"
				}
				mc := media.Config{
					STTProvider:  p.Provider,
					STTModel:     model,
					STTAPIKeyRef: apiKey,
					STTBaseURL:   p.BaseURL,
				}
				cl = media.New(mc, func(ref string) string { return ref })
				break
			}
		}
	}
	if cl == nil {
		cl = a.mediaClient
	}
	if cl == nil {
		return "", fmt.Errorf("media client not configured — set up STT provider in Settings → Media")
	}
	audioBytes, err := base64.StdEncoding.DecodeString(audioBase64)
	if err != nil {
		return "", fmt.Errorf("invalid base64 audio: %w", err)
	}
	mimeType := "audio/webm"
	if strings.HasSuffix(strings.ToLower(fileName), ".mp3") {
		mimeType = "audio/mpeg"
	} else if strings.HasSuffix(strings.ToLower(fileName), ".wav") {
		mimeType = "audio/wav"
	} else if strings.HasSuffix(strings.ToLower(fileName), ".ogg") {
		mimeType = "audio/ogg"
	} else if strings.HasSuffix(strings.ToLower(fileName), ".m4a") {
		mimeType = "audio/m4a"
	}
	result, err := cl.Transcribe(a.ctx, audioBytes, fileName, mimeType)
	if err != nil {
		return "", err
	}
	return result.Text, nil
}

// MediaTextToSpeech converts text to speech and returns a base64-encoded MP3.
// opts map keys: voice ("alloy"/"echo"/"fable"/"onyx"/"nova"/"shimmer"), model (override), profile_name (use LLM profile creds).
func (a *App) MediaTextToSpeech(text string, opts map[string]interface{}) (map[string]interface{}, error) {
	var cl *media.Client
	if profileName, _ := opts["profile_name"].(string); profileName != "" && a.cfg != nil {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == profileName {
				apiKey := ""
				if p.APIKeyRef != "" && a.credStore != nil {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
				}
				// Use only the explicit TTS model from opts — never the profile's
				// chat model (e.g. gpt-4o) which is not a valid TTS model.
				// If empty, media.TextToSpeech defaults to "tts-1".
				model, _ := opts["model"].(string)
				mc := media.Config{
					TTSProvider:  p.Provider,
					TTSModel:     model,
					TTSAPIKeyRef: apiKey,
					TTSBaseURL:   p.BaseURL,
				}
				cl = media.New(mc, func(ref string) string { return ref })
				break
			}
		}
	}
	if cl == nil {
		cl = a.mediaClient
	}
	if cl == nil {
		return nil, fmt.Errorf("media client not configured — set up TTS provider in Settings → Media")
	}
	voice, _ := opts["voice"].(string)
	result, err := cl.TextToSpeech(a.ctx, text, voice)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"audio_base64": result.AudioBase64,
		"mime_type":    result.MimeType,
	}, nil
}

// MediaGenerateImage generates an image from a text prompt.
// opts map keys: size, quality, n, style, model (override), profile_name (use LLM profile creds).
func (a *App) MediaGenerateImage(prompt string, opts map[string]interface{}) (map[string]interface{}, error) {
	// Build an ephemeral client from the active LLM profile when opts supply one
	var cl *media.Client
	if profileName, _ := opts["profile_name"].(string); profileName != "" && a.cfg != nil {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == profileName {
				apiKey := ""
				if p.APIKeyRef != "" && a.credStore != nil {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
				}
				model := p.Model
				// If the caller passed an explicit model, use it; otherwise use profile's model
				if mv, _ := opts["model"].(string); mv != "" {
					model = mv
				}
				// If still no image-capable model, fall back to gpt-image-1
				if model == "" || (!strings.Contains(strings.ToLower(model), "gpt-image") &&
					!strings.Contains(strings.ToLower(model), "dall-e")) {
					model = "gpt-image-1"
				}
				mc := media.Config{
					ImageProvider:  p.Provider,
					ImageModel:     model,
					ImageAPIKeyRef: apiKey,
					ImageBaseURL:   p.BaseURL,
				}
				cl = media.New(mc, func(ref string) string { return ref })
				break
			}
		}
	}
	if cl == nil {
		cl = a.mediaClient
	}
	if cl == nil {
		return nil, fmt.Errorf("media client not configured — select a provider profile or set up image provider in Settings → Media")
	}
	imgOpts := media.ImageOptions{
		Size:    "1024x1024",
		Quality: "standard",
		N:       1,
	}
	if v, ok := opts["size"].(string); ok && v != "" {
		imgOpts.Size = v
	}
	if v, ok := opts["quality"].(string); ok && v != "" {
		imgOpts.Quality = v
	}
	if v, ok := opts["style"].(string); ok && v != "" {
		imgOpts.Style = v
	}
	if v, ok := opts["n"].(float64); ok && v > 0 {
		imgOpts.N = int(v)
	}

	result, err := cl.GenerateImage(a.ctx, prompt, imgOpts)
	if err != nil {
		return nil, err
	}

	images := make([]map[string]interface{}, 0, len(result.Images))
	for _, img := range result.Images {
		entry := map[string]interface{}{"mime_type": img.MimeType}
		if img.Base64 != "" {
			entry["b64_json"] = img.Base64
		} else {
			entry["url"] = img.URL
		}
		images = append(images, entry)
	}
	return map[string]interface{}{
		"images":         images,
		"revised_prompt": result.RevisedPrompt,
	}, nil
}

// MediaGenerateVideo generates a video from a text prompt.
// opts map keys: duration ("5"), aspect_ratio ("16:9"), quality ("standard"/"hd"), model (override), profile_name (use LLM profile creds).
func (a *App) MediaGenerateVideo(prompt string, opts map[string]interface{}) (map[string]interface{}, error) {
	// Build an ephemeral client from the active LLM profile when opts supply one
	var cl *media.Client
	if profileName, _ := opts["profile_name"].(string); profileName != "" && a.cfg != nil {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == profileName {
				apiKey := ""
				if p.APIKeyRef != "" && a.credStore != nil {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
				}
				model := p.Model
				if mv, _ := opts["model"].(string); mv != "" {
					model = mv
				}
				mc := media.Config{
					VideoProvider:  p.Provider,
					VideoModel:     model,
					VideoAPIKeyRef: apiKey,
					VideoBaseURL:   p.BaseURL,
				}
				cl = media.New(mc, func(ref string) string { return ref })
				break
			}
		}
	}
	if cl == nil {
		cl = a.mediaClient
	}
	if cl == nil {
		return nil, fmt.Errorf("media client not configured — select a provider profile or set up video provider in Settings → Media")
	}
	vidOpts := media.VideoOptions{
		Duration:    "5",
		AspectRatio: "16:9",
	}
	if v, ok := opts["duration"].(string); ok && v != "" {
		vidOpts.Duration = v
	}
	if v, ok := opts["aspect_ratio"].(string); ok && v != "" {
		vidOpts.AspectRatio = v
	}
	if v, ok := opts["quality"].(string); ok && v != "" {
		vidOpts.Quality = v
	}

	result, err := cl.GenerateVideo(a.ctx, prompt, vidOpts)
	if err != nil {
		return nil, err
	}

	out := map[string]interface{}{
		"status":    result.Status,
		"mime_type": result.MimeType,
	}
	if result.URL != "" {
		out["url"] = result.URL
	}
	if result.Base64 != "" {
		out["b64"] = result.Base64
	}
	if result.JobID != "" {
		out["job_id"] = result.JobID
	}
	return out, nil
}

// MediaGenerateAudio generates spoken audio from a text prompt.
// opts map keys: voice, speed (float), format ("mp3"/"opus"/"aac"/"flac"), model (override), profile_name.
func (a *App) MediaGenerateAudio(text string, opts map[string]interface{}) (map[string]interface{}, error) {
	var cl *media.Client
	if profileName, _ := opts["profile_name"].(string); profileName != "" && a.cfg != nil {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == profileName {
				apiKey := ""
				if p.APIKeyRef != "" && a.credStore != nil {
					vaultKey := strings.TrimPrefix(p.APIKeyRef, "vault:")
					if val, err := a.credStore.Get(vaultKey, "profile"); err == nil {
						apiKey = string(val)
					}
				}
				model := p.Model
				if mv, _ := opts["model"].(string); mv != "" {
					model = mv
				}
				mc := media.Config{
					TTSProvider:  p.Provider,
					TTSModel:     model,
					TTSAPIKeyRef: apiKey,
					TTSBaseURL:   p.BaseURL,
				}
				cl = media.New(mc, func(ref string) string { return ref })
				break
			}
		}
	}
	if cl == nil {
		cl = a.mediaClient
	}
	if cl == nil {
		return nil, fmt.Errorf("media client not configured — select a provider profile or set up TTS provider in Settings → Media")
	}
	audOpts := media.AudioOptions{}
	if v, _ := opts["voice"].(string); v != "" {
		audOpts.Voice = v
	}
	if v, _ := opts["format"].(string); v != "" {
		audOpts.Format = v
	}
	if v, ok := opts["speed"].(float64); ok && v > 0 {
		audOpts.Speed = v
	}
	result, err := cl.GenerateAudio(a.ctx, text, audOpts)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"audio_base64": result.AudioBase64,
		"mime_type":    result.MimeType,
	}, nil
}

// MediaRecordingAvailable returns true if native recording (ffmpeg) is available on this machine.
// The frontend uses this to decide whether to show the microphone button.
func (a *App) MediaRecordingAvailable() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// MediaStartRecording starts native microphone recording via ffmpeg.
// Used as a fallback when navigator.mediaDevices is unavailable in the Wails WebView.
func (a *App) MediaStartRecording() error {
	if a.recordingCmd != nil {
		return fmt.Errorf("recording already in progress")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("ffmpeg not found — install ffmpeg to enable microphone recording (brew install ffmpeg)")
	}
	tmp, err := os.CreateTemp("", "squadlogic_rec_*.wav")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmp.Close()
	a.recordingFile = tmp.Name()

	var args []string
	switch goos.GOOS {
	case "darwin":
		args = []string{"-f", "avfoundation", "-i", ":0", "-ar", "16000", "-ac", "1", "-y", a.recordingFile}
	case "linux":
		args = []string{"-f", "alsa", "-i", "default", "-ar", "16000", "-ac", "1", "-y", a.recordingFile}
	case "windows":
		args = []string{"-f", "dshow", "-i", "audio=Microphone", "-ar", "16000", "-ac", "1", "-y", a.recordingFile}
	default:
		return fmt.Errorf("microphone recording not supported on this platform")
	}
	a.recordingCmd = exec.CommandContext(a.ctx, ffmpeg, args...)
	utils.HideWindow(a.recordingCmd)
	if err := a.recordingCmd.Start(); err != nil {
		a.recordingCmd = nil
		os.Remove(a.recordingFile)
		return fmt.Errorf("failed to start recording: %w", err)
	}
	return nil
}

// MediaStopRecording stops the ffmpeg recording and returns the captured WAV as a base64 string.
func (a *App) MediaStopRecording() (string, error) {
	cmd := a.recordingCmd
	file := a.recordingFile
	a.recordingCmd = nil
	a.recordingFile = ""
	if cmd == nil {
		return "", fmt.Errorf("no recording in progress")
	}
	_ = cmd.Process.Signal(os.Interrupt)
	_ = cmd.Wait()
	defer os.Remove(file)

	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("failed to read recording: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("recording is empty — check microphone permissions")
	}
	return base64.StdEncoding.EncodeToString(data), nil
}



// GetAuthProviders returns the list of configured SSO/auth providers for UI dropdowns.
func (a *App) GetAuthProviders() []map[string]string {
	var providers []map[string]string
	if a.cfg.Auth.Entra != nil && a.cfg.Auth.Entra.TenantID != "" {
		providers = append(providers, map[string]string{
			"id":   "entra",
			"name": "Microsoft Entra",
			"type": "oidc",
		})
	}
	if a.cfg.Auth.KeyCloak != nil && a.cfg.Auth.KeyCloak.ServerURL != "" {
		providers = append(providers, map[string]string{
			"id":   "keycloak",
			"name": "Keycloak",
			"type": "oidc",
		})
	}
	if a.cfg.Auth.Generic != nil && a.cfg.Auth.Generic.IssuerURL != "" {
		providers = append(providers, map[string]string{
			"id":   "generic",
			"name": "Generic OIDC",
			"type": "oidc",
		})
	}
	if a.cfg.Auth.BasicAuth != nil && a.cfg.Auth.BasicAuth.Username != "" {
		providers = append(providers, map[string]string{
			"id":   "basic",
			"name": "Basic Auth",
			"type": "basic",
		})
	}
	return providers
}

// --- Investigation Detail ---

// GetInvestigationDetail returns full details for a specific investigation.
func (a *App) GetInvestigationDetail(invID string) map[string]interface{} {
	inv, ok := a.supervisor.StateManager().GetInvestigation(invID)
	if !ok {
		return nil
	}

	jobs := make([]map[string]interface{}, len(inv.Jobs))
	for i, j := range inv.Jobs {
		jobs[i] = map[string]interface{}{
			"id":         j.ID,
			"agent_name": j.AgentName,
			"task_type":  j.TaskType,
			"params":     j.Params,
		}
	}

	results := make([]map[string]interface{}, len(inv.Results))
	for i, r := range inv.Results {
		results[i] = map[string]interface{}{
			"id":           r.ID,
			"job_id":       r.JobID,
			"agent_name":   r.AgentName,
			"status":       string(r.Status),
			"data":         r.Data,
			"error":        r.Error,
			"started_at":   r.StartedAt.Format(time.RFC3339),
			"completed_at": r.CompletedAt.Format(time.RFC3339),
			"duration_ms":  r.CompletedAt.Sub(r.StartedAt).Milliseconds(),
		}
	}

	return map[string]interface{}{
		"id":          inv.ID,
		"title":       inv.Title,
		"description": inv.Description,
		"status":      string(inv.Status),
		"environment": inv.Environment,
		"created_at":  inv.CreatedAt.Format(time.RFC3339),
		"updated_at":  inv.UpdatedAt.Format(time.RFC3339),
		"jobs":        jobs,
		"results":     results,
	}
}

// --- Headless adapter methods (CLI / Server) ---

// GetInvestigation delegates to GetInvestigationDetail.
func (a *App) GetInvestigation(id string) map[string]interface{} {
	return a.GetInvestigationDetail(id)
}

// Ask provides a simple question interface for CLI/server mode.
func (a *App) Ask(sessionID, query string) interface{} {
	msgs, err := a.ChatSendMessage(sessionID, query, "auto", "", "", nil)
	if err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	if len(msgs) > 0 {
		last := msgs[len(msgs)-1]
		return map[string]interface{}{
			"role":    string(last.Role),
			"content": last.Content,
		}
	}
	return map[string]interface{}{"content": ""}
}

// ListChatSessions returns chat sessions as interface{} for the server API.
func (a *App) ListChatSessions() interface{} {
	return a.ChatListSessions()
}

// --- Kubernetes helpers ---

// resolveK8sRunner resolves a kubectl runner by cluster name. Empty string returns the primary runner.
func (a *App) resolveK8sRunner(clusterName string) *kubectl.Runner {
	if clusterName != "" && a.k8sRunners != nil {
		if r, ok := a.k8sRunners[clusterName]; ok {
			return r
		}
		// Lazily create a runner for any kubeconfig context not yet in the map
		cfg := config.KubernetesConfig{
			Name:           clusterName,
			Context:        clusterName,
			KubeconfigPath: a.cfg.Kubernetes.KubeconfigPath,
		}
		r := kubectl.NewRunner(cfg)
		if r.Available() {
			a.k8sRunners[clusterName] = r
			return r
		}
	}
	return a.kubectlRunner
}

// GetK8sNamespaces returns available K8s namespaces.
func (a *App) GetK8sNamespaces() ([]string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.GetNamespaces(a.ctx)
}

// GetK8sNamespacesForCluster returns namespaces for a specific cluster.
func (a *App) GetK8sNamespacesForCluster(clusterName string) ([]string, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	return r.GetNamespaces(a.ctx)
}

// GetK8sContexts returns available kubectl contexts.
func (a *App) GetK8sContexts() ([]string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.GetContexts(a.ctx)
}

// GetK8sClusters returns configured cluster names for multi-cluster support.
func (a *App) GetK8sClusters() []map[string]interface{} {
	var clusters []map[string]interface{}
	for name, r := range a.k8sRunners {
		cfg := r.GetConfig()
		clusters = append(clusters, map[string]interface{}{
			"name":      name,
			"context":   cfg.Context,
			"namespace": cfg.Namespace,
			"available": r.Available(),
		})
	}
	return clusters
}

// GetK8sCurrentContext returns the currently active kubectl context.
func (a *App) GetK8sCurrentContext() string {
	if a.kubectlRunner == nil {
		return ""
	}
	return a.kubectlRunner.GetCurrentContext()
}

// SetK8sContext switches the active kubectl context at runtime.
func (a *App) SetK8sContext(ctx string) {
	if a.kubectlRunner != nil {
		a.kubectlRunner.SetContext(ctx)
	}
	if a.cfg != nil {
		a.cfg.Kubernetes.Context = ctx
	}
}

// SetK8sKubeconfig updates the kubeconfig path at runtime.
func (a *App) SetK8sKubeconfig(path string) {
	if a.kubectlRunner != nil {
		a.kubectlRunner.SetKubeconfigPath(path)
	}
	if a.cfg != nil {
		a.cfg.Kubernetes.KubeconfigPath = path
	}
}

// GetK8sPods returns pods in a namespace. Uses primary runner.
func (a *App) GetK8sPods(namespace string) ([]map[string]interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	pods, err := a.kubectlRunner.GetPods(a.ctx, namespace)
	if err != nil {
		return nil, err
	}
	return podInfoToMaps(pods), nil
}

// GetK8sPodsForCluster returns pods in a namespace for a specific cluster.
func (a *App) GetK8sPodsForCluster(clusterName, namespace string) ([]map[string]interface{}, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	pods, err := r.GetPods(a.ctx, namespace)
	if err != nil {
		return nil, err
	}
	return podInfoToMaps(pods), nil
}

// GetK8sAllPods returns pods across ALL namespaces (cluster-wide). Optionally specify cluster.
func (a *App) GetK8sAllPods(clusterName string) ([]map[string]interface{}, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	pods, err := r.GetAllPods(a.ctx)
	if err != nil {
		return nil, err
	}
	return podInfoToMaps(pods), nil
}

// GetK8sAllPodsAllClusters returns pods from ALL namespaces across ALL configured clusters.
func (a *App) GetK8sAllPodsAllClusters() ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for name, r := range a.k8sRunners {
		if r == nil || !r.Available() {
			continue
		}
		pods, err := r.GetAllPods(a.ctx)
		if err != nil {
			continue
		}
		for _, p := range pods {
			m := podInfoToMap(p)
			m["cluster"] = name
			all = append(all, m)
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no K8s clusters available or no pods found")
	}
	return all, nil
}

// GetK8sPodLogs returns logs from a specific pod. Optionally specify cluster.
func (a *App) GetK8sPodLogs(namespace, podName, container string, tailLines int) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.GetPodLogs(a.ctx, namespace, podName, container, tailLines)
}

// GetK8sPodLogsForCluster returns logs from a pod on a specific cluster.
func (a *App) GetK8sPodLogsForCluster(clusterName, namespace, podName, container string, tailLines int) (string, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return "", fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	return r.GetPodLogs(a.ctx, namespace, podName, container, tailLines)
}

// GetK8sPodMetrics returns CPU/memory usage for pods in a namespace (requires metrics-server).
func (a *App) GetK8sPodMetrics(namespace string) ([]map[string]interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	metrics, err := a.kubectlRunner.TopPods(a.ctx, namespace)
	if err != nil {
		return nil, err
	}
	return podMetricsToMaps(metrics), nil
}

// GetK8sPodMetricsAllNamespaces returns pod metrics cluster-wide. Optionally specify cluster.
func (a *App) GetK8sPodMetricsAllNamespaces(clusterName string) ([]map[string]interface{}, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	metrics, err := r.TopAllPods(a.ctx)
	if err != nil {
		return nil, err
	}
	return podMetricsToMaps(metrics), nil
}

// GetK8sNodeMetrics returns CPU/memory usage for all cluster nodes (requires metrics-server).
func (a *App) GetK8sNodeMetrics() ([]map[string]interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	metrics, err := a.kubectlRunner.TopNodes(a.ctx)
	if err != nil {
		return nil, err
	}
	return nodeMetricsToMaps(metrics), nil
}

// GetK8sNodeMetricsForCluster returns node metrics for a specific cluster.
func (a *App) GetK8sNodeMetricsForCluster(clusterName string) ([]map[string]interface{}, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	metrics, err := r.TopNodes(a.ctx)
	if err != nil {
		return nil, err
	}
	return nodeMetricsToMaps(metrics), nil
}

// GetK8sNodeMetricsAllClusters returns node metrics across ALL clusters.
func (a *App) GetK8sNodeMetricsAllClusters() ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for name, r := range a.k8sRunners {
		if r == nil || !r.Available() {
			continue
		}
		metrics, err := r.TopNodes(a.ctx)
		if err != nil {
			continue
		}
		for _, m := range metrics {
			out := map[string]interface{}{
				"name":       m.Name,
				"cpu":        m.CPU,
				"cpu_pct":    m.CPUPct,
				"memory":     m.Memory,
				"memory_pct": m.MemoryPct,
				"cluster":    name,
			}
			all = append(all, out)
		}
	}
	return all, nil
}

// ExecInPod runs a command inside a Kubernetes pod and returns stdout.
func (a *App) ExecInPod(namespace, pod, container, command string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	if command == "" {
		return "", fmt.Errorf("no command specified")
	}
	args := strings.Fields(command)
	return a.kubectlRunner.Exec(a.ctx, namespace, pod, container, args)
}

// ExecInPodForCluster runs a command in a pod on a specific cluster.
func (a *App) ExecInPodForCluster(clusterName, namespace, pod, container, command string) (string, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return "", fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	if command == "" {
		return "", fmt.Errorf("no command specified")
	}
	args := strings.Fields(command)
	return r.Exec(a.ctx, namespace, pod, container, args)
}

// --- K8s Resource CRUD (Lens-like) ---

// K8sGetResource returns a K8s resource as JSON (parsed). kind = "deployment", "configmap", "service", etc.
// If name is empty, returns the list of all resources of that kind.
func (a *App) K8sGetResource(kind, namespace, name string) (interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	raw, err := a.kubectlRunner.GetResource(a.ctx, kind, namespace, name)
	if err != nil {
		return nil, err
	}
	var result interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}
	return result, nil
}

// K8sGetResourceForCluster returns a resource from a specific cluster.
func (a *App) K8sGetResourceForCluster(clusterName, kind, namespace, name string) (interface{}, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return nil, fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	raw, err := r.GetResource(a.ctx, kind, namespace, name)
	if err != nil {
		return nil, err
	}
	var result interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}
	return result, nil
}

// K8sGetResourceYAML returns a resource as raw YAML string (for editing).
func (a *App) K8sGetResourceYAML(kind, namespace, name string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	if namespace == "" {
		namespace = "default"
	}
	args := []string{"get", kind}
	if name != "" {
		args = append(args, name)
	}
	args = append(args, "-n", namespace, "-o", "yaml")
	out, err := a.kubectlRunner.RunRaw(a.ctx, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// K8sApplyYAML applies a YAML manifest to the cluster.
func (a *App) K8sApplyYAML(yaml string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.ApplyYAML(a.ctx, yaml)
}

// K8sApplyYAMLForCluster applies a YAML manifest to a specific cluster.
func (a *App) K8sApplyYAMLForCluster(clusterName, yaml string) (string, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return "", fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	return r.ApplyYAML(a.ctx, yaml)
}

// K8sDeleteResource deletes a K8s resource.
func (a *App) K8sDeleteResource(kind, namespace, name string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.DeleteResource(a.ctx, kind, namespace, name)
}

// K8sDeleteResourceForCluster deletes a resource on a specific cluster.
func (a *App) K8sDeleteResourceForCluster(clusterName, kind, namespace, name string) (string, error) {
	r := a.resolveK8sRunner(clusterName)
	if r == nil || !r.Available() {
		return "", fmt.Errorf("kubectl not available for cluster %q", clusterName)
	}
	return r.DeleteResource(a.ctx, kind, namespace, name)
}

// K8sScaleDeployment scales a deployment to the specified replicas.
func (a *App) K8sScaleDeployment(namespace, name string, replicas int) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.ScaleDeployment(a.ctx, namespace, name, replicas)
}

// K8sRestartDeployment performs a rolling restart of a deployment.
func (a *App) K8sRestartDeployment(namespace, name string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.RestartDeployment(a.ctx, namespace, name)
}

// K8sGetCRDs returns all Custom Resource Definitions.
func (a *App) K8sGetCRDs() (interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	raw, err := a.kubectlRunner.GetCRDs(a.ctx)
	if err != nil {
		return nil, err
	}
	var result interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse CRDs: %w", err)
	}
	return result, nil
}

// K8sGetCRDResources returns instances of a CRD type.
func (a *App) K8sGetCRDResources(crdKind, namespace string) (interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	raw, err := a.kubectlRunner.GetCRDResources(a.ctx, crdKind, namespace)
	if err != nil {
		return nil, err
	}
	var result interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse CRD resources: %w", err)
	}
	return result, nil
}

// K8sGetAPIResources returns available API resource types.
func (a *App) K8sGetAPIResources() ([]map[string]string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	text, err := a.kubectlRunner.GetAPIResources(a.ctx)
	if err != nil {
		return nil, err
	}
	var resources []map[string]string
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		entry := map[string]string{
			"name":       fields[0],
			"apiVersion": fields[len(fields)-3],
			"namespaced": fields[len(fields)-2],
			"kind":       fields[len(fields)-1],
		}
		if len(fields) >= 5 {
			entry["shortNames"] = fields[1]
		}
		resources = append(resources, entry)
	}
	return resources, nil
}

// K8sDescribeResource returns detailed description of a resource.
func (a *App) K8sDescribeResource(kind, namespace, name string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.DescribeResource(a.ctx, kind, namespace, name)
}

// K8sGetContainers returns container names for a pod.
func (a *App) K8sGetContainers(namespace, podName string) ([]string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.GetContainers(a.ctx, namespace, podName)
}

// K8sGetEvents returns events in a namespace.
func (a *App) K8sGetEvents(namespace string) (string, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.GetEvents(a.ctx, namespace)
}

// K8sStartPortForward starts a port-forward to a pod or service.
// resourceType is "pod" or "svc", name is the resource name.
func (a *App) K8sStartPortForward(namespace, resourceType, name string, localPort, remotePort int) (map[string]interface{}, error) {
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}
	resource := resourceType + "/" + name
	pf, err := a.kubectlRunner.StartPortForward(namespace, resource, localPort, remotePort)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":         pf.ID,
		"namespace":  pf.Namespace,
		"resource":   pf.Resource,
		"localPort":  pf.LocalPort,
		"remotePort": pf.RemotePort,
	}, nil
}

// K8sStopPortForward stops an active port-forward by ID.
func (a *App) K8sStopPortForward(id string) error {
	if a.kubectlRunner == nil {
		return fmt.Errorf("kubectl not available")
	}
	return a.kubectlRunner.StopPortForward(id)
}

// K8sListPortForwards returns all active port-forwards.
func (a *App) K8sListPortForwards() []map[string]interface{} {
	if a.kubectlRunner == nil {
		return nil
	}
	forwards := a.kubectlRunner.ListPortForwards()
	result := make([]map[string]interface{}, len(forwards))
	for i, pf := range forwards {
		result[i] = map[string]interface{}{
			"id":         pf.ID,
			"namespace":  pf.Namespace,
			"resource":   pf.Resource,
			"localPort":  pf.LocalPort,
			"remotePort": pf.RemotePort,
		}
	}
	return result
}

// --- K8s AI ---

// K8sAIAvailable returns true if AI assistance is configured.
func (a *App) K8sAIAvailable() bool {
	return a.k8sAI != nil && a.k8sAI.Available()
}

// K8sAIGenerate generates Kubernetes YAML from a natural language description.
func (a *App) K8sAIGenerate(description string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	return a.k8sAI.Generate(a.ctx, description)
}

// K8sAIExplain returns a plain-English explanation of a Kubernetes manifest.
func (a *App) K8sAIExplain(yaml string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	return a.k8sAI.Explain(a.ctx, yaml)
}

// K8sAIValidate checks YAML for issues and suggests fixes.
func (a *App) K8sAIValidate(yaml string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	return a.k8sAI.Validate(a.ctx, yaml)
}

// K8sAISecurityScan audits YAML for security best practices.
func (a *App) K8sAISecurityScan(yaml string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	return a.k8sAI.SecurityScan(a.ctx, yaml)
}

// K8sAIOptimize suggests resource optimization improvements.
func (a *App) K8sAIOptimize(yaml string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	return a.k8sAI.Optimize(a.ctx, yaml)
}

// K8sAITroubleshoot gathers resource context and diagnoses issues.
func (a *App) K8sAITroubleshoot(kind, namespace, name string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}

	// Gather context automatically
	yamlArgs := []string{"get", kind}
	if name != "" {
		yamlArgs = append(yamlArgs, name)
	}
	if namespace != "" {
		yamlArgs = append(yamlArgs, "-n", namespace)
	}
	yamlArgs = append(yamlArgs, "-o", "yaml")
	yamlOut, _ := a.kubectlRunner.RunRaw(a.ctx, yamlArgs...)

	describeOut, _ := a.kubectlRunner.DescribeResource(a.ctx, kind, namespace, name)

	eventsStr := ""
	if evtRaw, err := a.kubectlRunner.GetEvents(a.ctx, namespace); err == nil {
		eventsStr = evtRaw
	}

	logsStr := ""
	if kind == "pod" && name != "" {
		logsStr, _ = a.kubectlRunner.GetPodLogs(a.ctx, namespace, name, "", 100)
	}

	return a.k8sAI.Troubleshoot(a.ctx, kind, name, string(yamlOut), describeOut, eventsStr, logsStr)
}

// K8sAIDiagnoseLogs fetches pod logs and sends them to AI for diagnosis.
// Supports time-range filtering (sinceSeconds like "5m","1h" or sinceTime as RFC3339),
// and keyword/spanID/traceID grep filtering on fetched logs.
func (a *App) K8sAIDiagnoseLogs(namespace, podName, container, sinceSeconds, sinceTime, keyword, spanID, traceID string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return "", fmt.Errorf("kubectl not available")
	}

	// Build filter options
	opts := &kubectl.LogFilterOpts{
		SinceSeconds: sinceSeconds,
		SinceTime:    sinceTime,
		Timestamps:   true,
	}
	// Collect grep keywords from keyword, spanID, traceID
	var keywords []string
	if keyword != "" {
		keywords = append(keywords, keyword)
	}
	if spanID != "" {
		keywords = append(keywords, spanID)
	}
	if traceID != "" {
		keywords = append(keywords, traceID)
	}
	opts.Keywords = keywords

	// Fetch more lines when filtering to ensure sufficient context
	tailLines := 200
	if len(keywords) > 0 {
		tailLines = 1000
	}

	var logsStr string
	var err error
	if container == "" || container == "__all__" {
		logsStr, err = a.kubectlRunner.GetPodLogsAllContainersFiltered(a.ctx, namespace, podName, tailLines, opts)
	} else {
		logsStr, err = a.kubectlRunner.GetPodLogsFiltered(a.ctx, namespace, podName, container, tailLines, opts)
	}
	if err != nil {
		return "", fmt.Errorf("failed to fetch logs: %w", err)
	}
	if logsStr == "" {
		if len(keywords) > 0 {
			return "No log lines matched the specified filters (keyword/spanID/traceID).", nil
		}
		return "No logs available for this pod/container.", nil
	}

	// Build filter context string for AI
	var filterParts []string
	if sinceSeconds != "" {
		filterParts = append(filterParts, "Time range: last "+sinceSeconds)
	} else if sinceTime != "" {
		filterParts = append(filterParts, "Since: "+sinceTime)
	}
	if keyword != "" {
		filterParts = append(filterParts, "Keyword filter: "+keyword)
	}
	if spanID != "" {
		filterParts = append(filterParts, "Span ID: "+spanID)
	}
	if traceID != "" {
		filterParts = append(filterParts, "Trace ID: "+traceID)
	}
	filterContext := ""
	if len(filterParts) > 0 {
		filterContext = strings.Join(filterParts, "\n")
	}

	describeOut, _ := a.kubectlRunner.DescribeResource(a.ctx, "pod", namespace, podName)

	return a.k8sAI.DiagnoseLogs(a.ctx, podName, container, logsStr, describeOut, filterContext)
}

// K8sAIChat handles free-form K8s questions with cluster context.
func (a *App) K8sAIChat(messagesJSON, currentYAML string) (string, error) {
	if a.k8sAI == nil || !a.k8sAI.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	var messages []k8sai.ChatMessage
	if err := json.Unmarshal([]byte(messagesJSON), &messages); err != nil {
		return "", fmt.Errorf("invalid messages: %w", err)
	}

	clusterCtx := ""
	ns := ""
	if a.kubectlRunner != nil {
		clusterCtx = a.kubectlRunner.GetCurrentContext()
	}

	return a.k8sAI.Chat(a.ctx, messages, clusterCtx, ns, currentYAML)
}

// --- K8s conversion helpers ---

func podInfoToMap(p kubectl.PodInfo) map[string]interface{} {
	return map[string]interface{}{
		"name":      p.Name,
		"namespace": p.Namespace,
		"status":    p.Status,
		"ready":     p.Ready,
		"restarts":  p.Restarts,
		"node":      p.Node,
	}
}

func podInfoToMaps(pods []kubectl.PodInfo) []map[string]interface{} {
	result := make([]map[string]interface{}, len(pods))
	for i, p := range pods {
		result[i] = podInfoToMap(p)
	}
	return result
}

func podMetricsToMaps(metrics []kubectl.PodMetrics) []map[string]interface{} {
	result := make([]map[string]interface{}, len(metrics))
	for i, m := range metrics {
		result[i] = map[string]interface{}{
			"name":      m.Name,
			"namespace": m.Namespace,
			"cpu":       m.CPU,
			"memory":    m.Memory,
		}
	}
	return result
}

func nodeMetricsToMaps(metrics []kubectl.NodeMetrics) []map[string]interface{} {
	result := make([]map[string]interface{}, len(metrics))
	for i, m := range metrics {
		result[i] = map[string]interface{}{
			"name":       m.Name,
			"cpu":        m.CPU,
			"cpu_pct":    m.CPUPct,
			"memory":     m.Memory,
			"memory_pct": m.MemoryPct,
		}
	}
	return result
}

// --- Workflow Methods ---

// ListWorkflows returns all workflow definitions (built-in + custom).
func (a *App) ListWorkflows() []map[string]interface{} {
	defs := a.workflowRunner.ListWorkflows()
	result := make([]map[string]interface{}, len(defs))
	for i, d := range defs {
		stepNames := make([]string, len(d.Steps))
		for j, s := range d.Steps {
			stepNames[j] = s.Name
		}
		result[i] = map[string]interface{}{
			"id":          d.ID,
			"name":        d.Name,
			"description": d.Description,
			"category":    d.Category,
			"step_count":  len(d.Steps),
			"steps":       stepNames,
			"params":      d.Params,
		}
	}
	return result
}

// GetWorkflowDetail returns full workflow definition.
func (a *App) GetWorkflowDetail(id string) map[string]interface{} {
	def, ok := a.workflowRunner.GetWorkflow(id)
	if !ok {
		return nil
	}
	steps := make([]map[string]interface{}, len(def.Steps))
	for i, s := range def.Steps {
		steps[i] = map[string]interface{}{
			"id":         s.ID,
			"name":       s.Name,
			"agent":      s.Agent,
			"task_type":  s.TaskType,
			"params":     s.Params,
			"condition":  string(s.Condition),
			"on_failure": s.OnFailure,
			"pass_data":  s.PassData,
		}
	}
	return map[string]interface{}{
		"id":          def.ID,
		"name":        def.Name,
		"description": def.Description,
		"category":    def.Category,
		"steps":       steps,
		"params":      def.Params,
	}
}

// RunWorkflow starts a workflow execution.
func (a *App) RunWorkflow(workflowID, environment string, params map[string]interface{}) (map[string]interface{}, error) {
	runID, err := a.workflowRunner.Execute(a.ctx, workflowID, environment, params)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"run_id": runID}, nil
}

// DryRunWorkflow validates a workflow without executing it.
func (a *App) DryRunWorkflow(workflowID string, params map[string]interface{}) (map[string]interface{}, error) {
	result, err := a.workflowRunner.DryRun(workflowID, params)
	if err != nil {
		return nil, err
	}
	issues := make([]map[string]interface{}, len(result.Issues))
	for i, iss := range result.Issues {
		issues[i] = map[string]interface{}{
			"step_index": iss.StepIndex,
			"step_name":  iss.StepName,
			"severity":   iss.Severity,
			"message":    iss.Message,
		}
	}
	return map[string]interface{}{
		"workflow_id":   result.WorkflowID,
		"workflow_name": result.WorkflowName,
		"total_steps":   result.TotalSteps,
		"issues":        issues,
		"valid":         result.Valid,
	}, nil
}

// ListWorkflowRuns returns all workflow runs.
func (a *App) ListWorkflowRuns() []map[string]interface{} {
	runs := a.workflowRunner.ListRuns()
	result := make([]map[string]interface{}, len(runs))
	for i, r := range runs {
		result[i] = map[string]interface{}{
			"id":            r.ID,
			"workflow_id":   r.WorkflowID,
			"workflow_name": r.WorkflowName,
			"status":        string(r.Status),
			"environment":   r.Environment,
			"current_step":  r.CurrentStep,
			"total_steps":   r.TotalSteps,
			"started_at":    r.StartedAt.Format(time.RFC3339),
			"duration_ms":   r.DurationMs,
		}
		if !r.CompletedAt.IsZero() {
			result[i]["completed_at"] = r.CompletedAt.Format(time.RFC3339)
		}
	}
	return result
}

// GetWorkflowRun returns detailed status of a workflow run.
func (a *App) GetWorkflowRun(runID string) map[string]interface{} {
	run, ok := a.workflowRunner.GetRun(runID)
	if !ok {
		return nil
	}
	stepResults := make([]map[string]interface{}, len(run.StepResults))
	for i, sr := range run.StepResults {
		stepResults[i] = map[string]interface{}{
			"step_id":      sr.StepID,
			"step_name":    sr.StepName,
			"agent":        sr.Agent,
			"status":       sr.Status,
			"data":         sr.Data,
			"error":        sr.Error,
			"started_at":   sr.StartedAt.Format(time.RFC3339),
			"completed_at": sr.CompletedAt.Format(time.RFC3339),
			"duration_ms":  sr.DurationMs,
		}
	}
	result := map[string]interface{}{
		"id":            run.ID,
		"workflow_id":   run.WorkflowID,
		"workflow_name": run.WorkflowName,
		"status":        string(run.Status),
		"environment":   run.Environment,
		"params":        run.Params,
		"current_step":  run.CurrentStep,
		"total_steps":   run.TotalSteps,
		"step_results":  stepResults,
		"started_at":    run.StartedAt.Format(time.RFC3339),
		"duration_ms":   run.DurationMs,
	}
	if !run.CompletedAt.IsZero() {
		result["completed_at"] = run.CompletedAt.Format(time.RFC3339)
	}
	return result
}

// SaveCustomWorkflow saves a custom workflow definition.
func (a *App) SaveCustomWorkflow(workflowJSON string) (map[string]interface{}, error) {
	def, err := a.workflowRunner.SaveWorkflow([]byte(workflowJSON))
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":   def.ID,
		"name": def.Name,
	}, nil
}

// DeleteWorkflow removes a custom workflow.
func (a *App) DeleteWorkflow(id string) error {
	return a.workflowRunner.DeleteWorkflow(id)
}

// ---- Workflow Jobs ----

// SaveWorkflowJob creates or updates a saved workflow job (template + params + environment).
func (a *App) SaveWorkflowJob(jobJSON string) (map[string]interface{}, error) {
	var input struct {
		ID          string                 `json:"id"`
		Name        string                 `json:"name"`
		WorkflowID  string                 `json:"workflow_id"`
		Environment string                 `json:"environment"`
		Params      map[string]interface{} `json:"params"`
	}
	if err := json.Unmarshal([]byte(jobJSON), &input); err != nil {
		return nil, fmt.Errorf("invalid job JSON: %w", err)
	}

	// Get workflow name
	wfName := ""
	if def, ok := a.workflowRunner.GetWorkflow(input.WorkflowID); ok {
		wfName = def.Name
	}

	job := &workflow.Job{
		ID:           input.ID,
		Name:         input.Name,
		WorkflowID:   input.WorkflowID,
		WorkflowName: wfName,
		Environment:  input.Environment,
		Params:       input.Params,
	}

	// If editing existing, preserve created_at and run history
	if input.ID != "" {
		if existing, ok := a.workflowRunner.GetJob(input.ID); ok {
			job.CreatedAt = existing.CreatedAt
			job.LastRunID = existing.LastRunID
			job.LastRunAt = existing.LastRunAt
			job.LastStatus = existing.LastStatus
			job.RunCount = existing.RunCount
		}
	}

	if err := a.workflowRunner.SaveJob(job); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":   job.ID,
		"name": job.Name,
	}, nil
}

// ListWorkflowJobs returns all saved jobs.
func (a *App) ListWorkflowJobs() []map[string]interface{} {
	jobs := a.workflowRunner.ListJobs()
	result := make([]map[string]interface{}, len(jobs))
	for i, j := range jobs {
		result[i] = map[string]interface{}{
			"id":            j.ID,
			"name":          j.Name,
			"workflow_id":   j.WorkflowID,
			"workflow_name": j.WorkflowName,
			"environment":   j.Environment,
			"params":        j.Params,
			"created_at":    j.CreatedAt,
			"updated_at":    j.UpdatedAt,
			"last_run_id":   j.LastRunID,
			"last_run_at":   j.LastRunAt,
			"last_status":   j.LastStatus,
			"run_count":     j.RunCount,
		}
	}
	return result
}

// GetWorkflowJob returns a single job with full details.
func (a *App) GetWorkflowJob(jobID string) map[string]interface{} {
	j, ok := a.workflowRunner.GetJob(jobID)
	if !ok {
		return nil
	}
	return map[string]interface{}{
		"id":            j.ID,
		"name":          j.Name,
		"workflow_id":   j.WorkflowID,
		"workflow_name": j.WorkflowName,
		"environment":   j.Environment,
		"params":        j.Params,
		"created_at":    j.CreatedAt,
		"updated_at":    j.UpdatedAt,
		"last_run_id":   j.LastRunID,
		"last_run_at":   j.LastRunAt,
		"last_status":   j.LastStatus,
		"run_count":     j.RunCount,
	}
}

// RunWorkflowJob executes a saved job (rerun with stored params).
func (a *App) RunWorkflowJob(jobID string) (map[string]interface{}, error) {
	runID, err := a.workflowRunner.RunJob(a.ctx, jobID)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"run_id": runID, "job_id": jobID}, nil
}

// DeleteWorkflowJob removes a saved job.
func (a *App) DeleteWorkflowJob(jobID string) error {
	return a.workflowRunner.DeleteJob(jobID)
}

// GenerateWorkflowFromIntent uses the LLM to convert a natural-language intent
// into a structured workflow definition JSON.
func (a *App) GenerateWorkflowFromIntent(intent string) (map[string]interface{}, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return nil, fmt.Errorf("LLM not configured — set up an AI provider in Settings")
	}

	// Build resource context so the LLM knows what's available
	var resources []string
	for _, dc := range a.cfg.Database.Connections {
		resources = append(resources, fmt.Sprintf("DB: %s (%s, host: %s, db: %s)", dc.Name, dc.Driver, dc.Host, dc.Database))
	}
	for _, jc := range a.cfg.AllJiraConfigs() {
		resources = append(resources, fmt.Sprintf("Jira: %s (%s, project: %s)", jc.Name, jc.URL, jc.ProjectKey))
	}
	for _, gc := range a.cfg.AllGitHubConfigs() {
		resources = append(resources, fmt.Sprintf("GitHub: %s (%s)", gc.Name, gc.Repo))
	}
	for _, cc := range a.cfg.AllConfluenceConfigs() {
		resources = append(resources, fmt.Sprintf("Confluence: %s (%s, space: %s)", cc.Name, cc.URL, cc.SpaceKey))
	}
	if a.cfg.Kubernetes.Context != "" {
		resources = append(resources, fmt.Sprintf("Kubernetes: context=%s, namespace=%s", a.cfg.Kubernetes.Context, a.cfg.Kubernetes.Namespace))
	}
	if a.cfg.Prometheus.URL != "" {
		resources = append(resources, fmt.Sprintf("Prometheus: %s", a.cfg.Prometheus.URL))
	}
	for _, svc := range a.cfg.Targets.Services {
		resources = append(resources, fmt.Sprintf("Service: %s (%s)", svc.Name, svc.BaseURL))
	}
	for _, env := range a.cfg.Environments {
		resources = append(resources, fmt.Sprintf("Environment: %s", env.Name))
	}

	resourceCtx := "No resources configured."
	if len(resources) > 0 {
		resourceCtx = strings.Join(resources, "\n")
	}

	systemPrompt := `You are a workflow generator for SquadLogic. Convert the user's intent into a structured workflow JSON.

Available agents and their task_types:
- UITester: ui_test (page_load, element_check, accessibility_check, screenshot, playwright_test)
- APIProbe: http_request, http_test
- TestRunner: http_test, smoke_test
- EnvManager: health_check
- OpsGuard: k8s_logs, pod_status, event_watch, deployment_health
- SecurityScanner: check_secrets, check_csp
- DataTrace: sql_query
- MetricsCollector: prometheus_query
- TaskMaster: create_issue

Step conditions: "always", "prev_success", "prev_failed", "all_success"
On failure: "stop", "continue"
Param types: "string", "number", "boolean", "select"

Configured resources:
` + resourceCtx + `

Return ONLY valid JSON (no markdown fences) with this structure:
{
  "name": "Workflow Name",
  "description": "What this workflow does",
  "category": "e2e|api|smoke|security|custom",
  "steps": [
    {
      "id": "step-1",
      "name": "Step Name",
      "agent": "AgentName",
      "task_type": "task_type",
      "params": {"key": "value or {{param_name}}"},
      "condition": "always",
      "on_failure": "stop"
    }
  ],
  "params": {
    "param_name": {
      "label": "Display Label",
      "type": "string",
      "default": "",
      "required": true,
      "placeholder": "hint text"
    }
  }
}

Use the configured resources (database names, service URLs, K8s namespace, etc.) to pre-fill sensible defaults. Generate 2-6 steps that accomplish the user's goal.`

	resp, err := a.llmClient.Complete(a.ctx, systemPrompt, intent)
	if err != nil {
		return nil, fmt.Errorf("LLM error: %w", err)
	}

	// Clean up response — strip markdown fences if present
	raw := strings.TrimSpace(resp.Content)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var result map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("LLM returned invalid JSON: %w", err)
	}
	return result, nil
}

// GetConfiguredResources returns all configured resources for workflow parameter dropdowns.
func (a *App) GetConfiguredResources() map[string]interface{} {
	result := map[string]interface{}{}

	// Databases
	var dbs []map[string]string
	for _, dc := range a.cfg.Database.Connections {
		dbs = append(dbs, map[string]string{
			"name": dc.Name, "driver": dc.Driver, "host": dc.Host, "database": dc.Database,
		})
	}
	result["databases"] = dbs

	// Jira
	var jiras []map[string]string
	for _, jc := range a.cfg.AllJiraConfigs() {
		jiras = append(jiras, map[string]string{
			"name": jc.Name, "url": jc.URL, "project_key": jc.ProjectKey,
		})
	}
	result["jira"] = jiras

	// GitHub
	var ghList []map[string]string
	for _, gc := range a.cfg.AllGitHubConfigs() {
		ghList = append(ghList, map[string]string{
			"name": gc.Name, "repo": gc.Repo,
		})
	}
	result["github"] = ghList

	// Confluence
	var confls []map[string]string
	for _, cc := range a.cfg.AllConfluenceConfigs() {
		confls = append(confls, map[string]string{
			"name": cc.Name, "url": cc.URL, "space_key": cc.SpaceKey,
		})
	}
	result["confluence"] = confls

	// Kubernetes
	if a.cfg.Kubernetes.Context != "" || a.cfg.Kubernetes.Namespace != "" {
		result["kubernetes"] = map[string]string{
			"context":   a.cfg.Kubernetes.Context,
			"namespace": a.cfg.Kubernetes.Namespace,
		}
	}

	// Prometheus
	if a.cfg.Prometheus.URL != "" {
		result["prometheus"] = map[string]string{"url": a.cfg.Prometheus.URL}
	}

	// Services / Targets
	var svcs []map[string]string
	for _, s := range a.cfg.Targets.Services {
		svcs = append(svcs, map[string]string{
			"name": s.Name, "base_url": s.BaseURL, "health_path": s.HealthPath,
		})
	}
	result["services"] = svcs

	// Environments
	var envs []string
	for _, e := range a.cfg.Environments {
		envs = append(envs, e.Name)
	}
	if len(envs) == 0 {
		envs = []string{"dev", "staging", "production"}
	}
	result["environments"] = envs

	// Agents
	var agentList []string
	if a.cfg.Agents.TestRunner {
		agentList = append(agentList, "TestRunner")
	}
	if a.cfg.Agents.OpsGuard {
		agentList = append(agentList, "OpsGuard")
	}
	if a.cfg.Agents.DataTrace {
		agentList = append(agentList, "DataTrace")
	}
	if a.cfg.Agents.TaskMaster {
		agentList = append(agentList, "TaskMaster")
	}
	if a.cfg.Agents.EnvManager {
		agentList = append(agentList, "EnvManager")
	}
	if a.cfg.Agents.APIProbe {
		agentList = append(agentList, "APIProbe")
	}
	if a.cfg.Agents.MetricsCollector {
		agentList = append(agentList, "MetricsCollector")
	}
	if a.cfg.Agents.SecurityScanner {
		agentList = append(agentList, "SecurityScanner")
	}
	if a.cfg.Agents.UITester {
		agentList = append(agentList, "UITester")
	}
	if a.cfg.Agents.SkillBuilder {
		agentList = append(agentList, "SkillBuilder")
	}
	result["agents"] = agentList

	return result
}

// --- Environment Profiles ---

// SaveEnvProfile creates or updates an environment profile.
func (a *App) SaveEnvProfile(profileJSON string) (map[string]interface{}, error) {
	if a.workflowRunner == nil {
		return nil, fmt.Errorf("workflow engine not initialized")
	}
	var p workflow.EnvProfile
	if err := json.Unmarshal([]byte(profileJSON), &p); err != nil {
		return nil, fmt.Errorf("invalid profile JSON: %w", err)
	}
	if err := a.workflowRunner.SaveEnvProfile(&p); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(p)
	var out map[string]interface{}
	json.Unmarshal(b, &out)
	return out, nil
}

// ListEnvProfiles returns all saved environment profiles.
func (a *App) ListEnvProfiles() []map[string]interface{} {
	if a.workflowRunner == nil {
		return nil
	}
	profiles := a.workflowRunner.ListEnvProfiles()
	var result []map[string]interface{}
	for _, p := range profiles {
		b, _ := json.Marshal(p)
		var m map[string]interface{}
		json.Unmarshal(b, &m)
		result = append(result, m)
	}
	return result
}

// DeleteEnvProfile removes an environment profile.
func (a *App) DeleteEnvProfile(id string) error {
	if a.workflowRunner == nil {
		return fmt.Errorf("workflow engine not initialized")
	}
	return a.workflowRunner.DeleteEnvProfile(id)
}

// GetStepPalette returns the step blocks available for the visual workflow builder.
func (a *App) GetStepPalette() []map[string]interface{} {
	blocks := workflow.GetStepPalette()
	// Append dynamic skill blocks from the skill registry
	blocks = append(blocks, workflow.GetSkillPaletteBlocks(a.skillRegistry)...)
	var result []map[string]interface{}
	for _, b := range blocks {
		data, _ := json.Marshal(b)
		var m map[string]interface{}
		json.Unmarshal(data, &m)
		result = append(result, m)
	}
	return result
}

// --- Payload Management ---

// SavePayload stores a reusable test payload.
func (a *App) SavePayload(name string, data map[string]interface{}) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	return a.dataStore.SavePayload(name, data)
}

// ListPayloads returns names of all saved payloads.
func (a *App) ListPayloads() ([]string, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	return a.dataStore.ListPayloads()
}

// LoadPayload retrieves a saved payload by name.
func (a *App) LoadPayload(name string) (map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	var data map[string]interface{}
	if err := a.dataStore.LoadPayload(name, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// DeletePayload removes a saved payload.
func (a *App) DeletePayload(name string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	return a.dataStore.DeletePayload(name)
}

// --- Discovery APIs ---

// SaveDiscovery saves or updates a discovery definition.
func (a *App) SaveDiscovery(discoveryJSON string) (map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	var disc core.Discovery
	if err := json.Unmarshal([]byte(discoveryJSON), &disc); err != nil {
		return nil, fmt.Errorf("invalid discovery JSON: %w", err)
	}
	if disc.ID == "" {
		disc.ID = uuid.New().String()
	}
	if disc.CreatedAt.IsZero() {
		disc.CreatedAt = time.Now()
	}
	disc.UpdatedAt = time.Now()
	if err := a.dataStore.SaveDiscovery(disc.ID, &disc); err != nil {
		return nil, err
	}
	return map[string]interface{}{"id": disc.ID, "name": disc.Name}, nil
}

// ListDiscoveries returns all saved discoveries.
func (a *App) ListDiscoveries() []map[string]interface{} {
	if a.dataStore == nil {
		return nil
	}
	ids, err := a.dataStore.ListDiscoveries()
	if err != nil {
		return nil
	}
	var result []map[string]interface{}
	for _, id := range ids {
		var disc core.Discovery
		if err := a.dataStore.LoadDiscovery(id, &disc); err != nil {
			continue
		}
		result = append(result, map[string]interface{}{
			"id":            disc.ID,
			"name":          disc.Name,
			"type":          string(disc.Type),
			"base_url":      disc.BaseURL,
			"description":   disc.Description,
			"version_count": len(disc.Versions),
			"created_at":    disc.CreatedAt.Format(time.RFC3339),
			"updated_at":    disc.UpdatedAt.Format(time.RFC3339),
		})
	}
	return result
}

// GetDiscovery returns a full discovery with all versions.
func (a *App) GetDiscovery(id string) map[string]interface{} {
	if a.dataStore == nil {
		return nil
	}
	var disc core.Discovery
	if err := a.dataStore.LoadDiscovery(id, &disc); err != nil {
		return nil
	}
	b, _ := json.Marshal(disc)
	var result map[string]interface{}
	json.Unmarshal(b, &result)
	return result
}

// DeleteDiscovery removes a discovery.
func (a *App) DeleteDiscovery(id string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	return a.dataStore.DeleteDiscovery(id)
}

// RunUIDiscovery executes UI discovery: crawl or element discovery.
func (a *App) RunUIDiscovery(action string, params map[string]interface{}) (map[string]interface{}, error) {
	params["action"] = action
	job := &core.Job{
		ID:       uuid.New().String(),
		TaskType: "ui_crawl",
		Params:   params,
	}
	agent, ok := a.supervisor.GetAgent("UIDiscovery")
	if !ok || agent == nil {
		return nil, fmt.Errorf("UIDiscovery agent not available")
	}
	result, err := agent.Execute(a.ctx, job)
	if err != nil {
		return nil, err
	}
	if result.Status == core.AgentStatusFailed {
		return nil, fmt.Errorf("%s", result.Error)
	}
	return result.Data, nil
}

// RunAPIDiscovery executes API discovery: parse spec or generate tests.
func (a *App) RunAPIDiscovery(action string, params map[string]interface{}) (map[string]interface{}, error) {
	params["action"] = action
	job := &core.Job{
		ID:       uuid.New().String(),
		TaskType: "api_discover",
		Params:   params,
	}
	agent, ok := a.supervisor.GetAgent("APIDiscovery")
	if !ok || agent == nil {
		return nil, fmt.Errorf("APIDiscovery agent not available")
	}
	result, err := agent.Execute(a.ctx, job)
	if err != nil {
		return nil, err
	}
	if result.Status == core.AgentStatusFailed {
		return nil, fmt.Errorf("%s", result.Error)
	}
	return result.Data, nil
}

// --- SSO Session Management ---

// ListSSOSessions returns all saved SSO sessions with metadata (no storage state blob).
func (a *App) ListSSOSessions() ([]map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	files, err := a.dataStore.ListFiles("sessions", ".json")
	if err != nil {
		return nil, err
	}
	var sessions []map[string]interface{}
	for _, f := range files {
		var sess core.SSOSession
		if err := a.dataStore.LoadJSON("sessions", f, &sess); err != nil {
			continue
		}
		expired := time.Now().After(sess.ExpiresAt)
		if expired {
			_ = a.dataStore.DeleteFile("sessions", f)
			continue
		}
		sessions = append(sessions, map[string]interface{}{
			"domain":     sess.Domain,
			"created_at": sess.CreatedAt.Format(time.RFC3339),
			"expires_at": sess.ExpiresAt.Format(time.RFC3339),
		})
	}
	return sessions, nil
}

// DeleteSSOSession removes a saved SSO session for the given domain.
func (a *App) DeleteSSOSession(domain string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	safe := strings.ReplaceAll(domain, ":", "_")
	safe = strings.ReplaceAll(safe, "/", "_")
	return a.dataStore.DeleteFile("sessions", safe+".json")
}

// ClearAllSSOSessions removes all saved SSO sessions.
func (a *App) ClearAllSSOSessions() error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	files, err := a.dataStore.ListFiles("sessions", ".json")
	if err != nil {
		return err
	}
	for _, f := range files {
		_ = a.dataStore.DeleteFile("sessions", f)
	}
	return nil
}

// --- Storage Info ---

// GetStorageInfo returns info about the local file storage.
func (a *App) GetStorageInfo() map[string]interface{} {
	if a.dataStore == nil {
		return map[string]interface{}{"error": "data store not initialized"}
	}
	return a.dataStore.GetStorageInfo()
}

// GetStoragePath returns the current storage root directory.
func (a *App) GetStoragePath() string {
	if a.dataStore == nil {
		return ""
	}
	return a.dataStore.RootDir()
}



// ===================== Jira Integration =====================

// firstJiraClient returns the first available Jira client from the map (used by frontend API methods).
func (a *App) firstJiraClient() *jira.Client {
	for _, c := range a.jiraClients {
		if c != nil && c.Available() {
			return c
		}
	}
	return nil
}

// firstConfluenceClient returns the first available Confluence client from the map.
func (a *App) firstConfluenceClient() *confluence.Client {
	for _, c := range a.confluClients {
		if c != nil && c.Available() {
			return c
		}
	}
	return nil
}

// firstGitHubClient returns the first available GitHub client from the map.
func (a *App) firstGitHubClient() *gitclient.Client {
	for _, c := range a.gitClients {
		if c != nil && c.Available() {
			return c
		}
	}
	return nil
}

// JiraSearchIssues runs a JQL search and returns matching issues.
func (a *App) JiraSearchIssues(jql string, limit int) ([]map[string]interface{}, error) {
	jc := a.firstJiraClient()
	if jc == nil {
		return nil, fmt.Errorf("Jira client not configured — set Jira URL, username, and API key in Settings > Integrations")
	}
	sr, err := jc.SearchIssues(a.ctx, jql, limit)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(sr.Issues))
	for i, iss := range sr.Issues {
		out[i] = map[string]interface{}{
			"key":      iss.Key,
			"summary":  iss.Summary,
			"status":   iss.Status,
			"type":     iss.Type,
			"priority": iss.Priority,
			"assignee": iss.Assignee,
			"labels":   iss.Labels,
			"created":  iss.Created,
			"updated":  iss.Updated,
		}
	}
	return out, nil
}

// JiraGetIssue returns detailed information about a single Jira issue.
func (a *App) JiraGetIssue(issueKey string) (map[string]interface{}, error) {
	jc := a.firstJiraClient()
	if jc == nil {
		return nil, fmt.Errorf("Jira client not configured — set Jira URL, username, and API key in Settings > Integrations")
	}
	iss, err := jc.GetIssue(a.ctx, issueKey)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"key":         iss.Key,
		"summary":     iss.Summary,
		"status":      iss.Status,
		"type":        iss.Type,
		"priority":    iss.Priority,
		"assignee":    iss.Assignee,
		"description": iss.Description,
		"labels":      iss.Labels,
		"created":     iss.Created,
		"updated":     iss.Updated,
	}, nil
}

// JiraCreateIssue creates a new issue in Jira.
func (a *App) JiraCreateIssue(projectKey, issueType, summary, description string, labels []string) (string, error) {
	jc := a.firstJiraClient()
	if jc == nil {
		return "", fmt.Errorf("Jira client not configured — set Jira URL, username, and API key in Settings > Integrations")
	}
	return jc.CreateIssue(a.ctx, projectKey, issueType, summary, description, labels)
}

// JiraAddComment adds a comment to an existing Jira issue.
func (a *App) JiraAddComment(issueKey, comment string) error {
	jc := a.firstJiraClient()
	if jc == nil {
		return fmt.Errorf("Jira client not configured — set Jira URL, username, and API key in Settings > Integrations")
	}
	return jc.AddComment(a.ctx, issueKey, comment)
}

// resolveJiraClient returns the Jira client for the given instance name, or first available.
func (a *App) resolveJiraClient(instanceName string) *jira.Client {
	if instanceName != "" {
		if jc, ok := a.jiraClients[instanceName]; ok && jc != nil && jc.Available() {
			return jc
		}
	}
	return a.firstJiraClient()
}

// JiraSearchIssuesOnInstance runs JQL search on a specific Jira instance.
func (a *App) JiraSearchIssuesOnInstance(instanceName, jql string, limit int) ([]map[string]interface{}, error) {
	jc := a.resolveJiraClient(instanceName)
	if jc == nil {
		return nil, fmt.Errorf("Jira client not configured")
	}
	sr, err := jc.SearchIssues(a.ctx, jql, limit)
	if err != nil {
		return nil, err
	}
	return jiraIssuesToMaps(sr.Issues), nil
}

// JiraSearchAllInstances runs a JQL query across ALL configured Jira instances.
// Returns results tagged with the instance name for cross-project visibility.
func (a *App) JiraSearchAllInstances(jql string, limit int) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for name, jc := range a.jiraClients {
		if jc == nil || !jc.Available() {
			continue
		}
		sr, err := jc.SearchIssues(a.ctx, jql, limit)
		if err != nil {
			continue
		}
		for _, iss := range sr.Issues {
			m := jiraIssueToMap(iss)
			m["instance"] = name
			all = append(all, m)
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no results from any Jira instance")
	}
	return all, nil
}

// JiraGetInstances returns the list of configured Jira instance names.
func (a *App) JiraGetInstances() []string {
	var names []string
	for name, jc := range a.jiraClients {
		if jc != nil && jc.Available() {
			names = append(names, name)
		}
	}
	return names
}

func jiraIssueToMap(iss jira.Issue) map[string]interface{} {
	return map[string]interface{}{
		"key":      iss.Key,
		"summary":  iss.Summary,
		"status":   iss.Status,
		"type":     iss.Type,
		"priority": iss.Priority,
		"assignee": iss.Assignee,
		"labels":   iss.Labels,
		"created":  iss.Created,
		"updated":  iss.Updated,
	}
}

func jiraIssuesToMaps(issues []jira.Issue) []map[string]interface{} {
	out := make([]map[string]interface{}, len(issues))
	for i, iss := range issues {
		out[i] = jiraIssueToMap(iss)
	}
	return out
}

// ===================== Confluence Integration =====================

// ConfluenceSearch searches Confluence pages using CQL.
func (a *App) ConfluenceSearch(cql string, limit int) ([]map[string]interface{}, error) {
	cc := a.firstConfluenceClient()
	if cc == nil {
		return nil, fmt.Errorf("Confluence client not configured — set Confluence URL and Jira credentials in Settings > Integrations")
	}
	sr, err := cc.SearchPages(a.ctx, cql, limit)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(sr.Pages))
	for i, p := range sr.Pages {
		out[i] = map[string]interface{}{
			"id":    p.ID,
			"title": p.Title,
			"space": p.Space,
			"url":   p.URL,
		}
	}
	return out, nil
}

// ConfluenceGetPage returns the full content of a Confluence page.
func (a *App) ConfluenceGetPage(pageID string) (map[string]interface{}, error) {
	cc := a.firstConfluenceClient()
	if cc == nil {
		return nil, fmt.Errorf("Confluence client not configured — set Confluence URL and Jira credentials in Settings > Integrations")
	}
	p, err := cc.GetPage(a.ctx, pageID)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":      p.ID,
		"title":   p.Title,
		"space":   p.Space,
		"version": p.Version,
		"body":    p.Body,
		"url":     p.URL,
	}, nil
}

// ===================== GitHub Code Integration =====================

// GitHubGetFile returns the decoded contents of a file from a GitHub repository.
func (a *App) GitHubGetFile(repo, path, ref string) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	fc, err := gc.GetFileContents(a.ctx, repo, path, ref)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"name":    fc.Name,
		"path":    fc.Path,
		"sha":     fc.SHA,
		"size":    fc.Size,
		"content": fc.Content,
	}, nil
}

// GitHubGetCommits returns recent commits for a repository (optionally filtered by path).
func (a *App) GitHubGetCommits(repo, path string, count int) ([]map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	commits, err := gc.GetRecentCommits(a.ctx, repo, path, count)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(commits))
	for i, c := range commits {
		out[i] = map[string]interface{}{
			"sha":     c.SHA,
			"message": c.Message,
			"author":  c.Author,
			"date":    c.Date,
			"url":     c.URL,
		}
	}
	return out, nil
}

// GitHubCompareBranches returns the diff between two branches.
func (a *App) GitHubCompareBranches(repo, base, head string) (string, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return "", fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	return gc.CompareBranches(a.ctx, repo, base, head)
}

// GitHubListPRs returns pull requests for a repository.
func (a *App) GitHubListPRs(repo, state string, limit int) ([]map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	prs, err := gc.ListPullRequests(a.ctx, repo, state, limit)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(prs))
	for i, pr := range prs {
		out[i] = map[string]interface{}{
			"number": pr.Number,
			"title":  pr.Title,
			"state":  pr.State,
			"author": pr.Author,
			"base":   pr.Base,
			"head":   pr.Head,
			"url":    pr.URL,
		}
	}
	return out, nil
}

// GitHubCreateIssue creates a new GitHub issue in a repository.
func (a *App) GitHubCreateIssue(repo, title, description string, labels []string) (string, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return "", fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	return gc.CreateIssue(a.ctx, repo, title, description, labels)
}

// GitHubGetPRDetail returns detailed info about a specific PR.
func (a *App) GitHubGetPRDetail(repo string, prNumber int) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	detail, err := gc.GetPRDetail(a.ctx, repo, prNumber)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"number":        detail.Number,
		"title":         detail.Title,
		"state":         detail.State,
		"author":        detail.Author,
		"base":          detail.Base,
		"head":          detail.Head,
		"url":           detail.URL,
		"additions":     detail.Additions,
		"deletions":     detail.Deletions,
		"changed_files": detail.ChangedFiles,
		"mergeable":     detail.Mergeable,
	}, nil
}

// GitHubGetPRFiles returns the list of files changed in a PR.
func (a *App) GitHubGetPRFiles(repo string, prNumber int) ([]map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	files, err := gc.GetPRFiles(a.ctx, repo, prNumber)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(files))
	for i, f := range files {
		out[i] = map[string]interface{}{
			"filename":  f.Filename,
			"status":    f.Status,
			"additions": f.Additions,
			"deletions": f.Deletions,
			"changes":   f.Changes,
		}
	}
	return out, nil
}

// GitHubPRBlastRadius performs a full blast radius / impact analysis on a PR.
func (a *App) GitHubPRBlastRadius(repo string, prNumber int) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured — set GitHub API URL, repo, and PAT in Settings > Integrations")
	}
	br, err := gc.AnalyzePRBlastRadius(a.ctx, repo, prNumber)
	if err != nil {
		return nil, err
	}

	// Convert impact areas
	areas := make([]map[string]interface{}, len(br.ImpactAreas))
	for i, ia := range br.ImpactAreas {
		areas[i] = map[string]interface{}{
			"name":        ia.Name,
			"category":    ia.Category,
			"file_count":  ia.FileCount,
			"additions":   ia.Additions,
			"deletions":   ia.Deletions,
			"files":       ia.Files,
			"risk_factor": ia.RiskFactor,
		}
	}

	// Convert dependencies
	deps := make([]map[string]interface{}, len(br.Dependencies))
	for i, d := range br.Dependencies {
		deps[i] = map[string]interface{}{
			"source":    d.Source,
			"target":    d.Target,
			"type":      d.Type,
			"direction": d.Direction,
		}
	}

	// Convert file tree
	var convertTree func(nodes []gitclient.FileTreeNode) []map[string]interface{}
	convertTree = func(nodes []gitclient.FileTreeNode) []map[string]interface{} {
		out := make([]map[string]interface{}, len(nodes))
		for i, n := range nodes {
			entry := map[string]interface{}{
				"name":     n.Name,
				"path":     n.Path,
				"type":     n.Type,
				"changes":  n.Changes,
				"category": n.Category,
			}
			if n.Status != "" {
				entry["status"] = n.Status
			}
			if len(n.Children) > 0 {
				entry["children"] = convertTree(n.Children)
			}
			out[i] = entry
		}
		return out
	}

	// Convert changed files
	changedFiles := make([]map[string]interface{}, len(br.ChangedFiles))
	for i, f := range br.ChangedFiles {
		changedFiles[i] = map[string]interface{}{
			"filename":  f.Filename,
			"status":    f.Status,
			"additions": f.Additions,
			"deletions": f.Deletions,
			"changes":   f.Changes,
		}
	}

	return map[string]interface{}{
		"pr": map[string]interface{}{
			"number":        br.PR.Number,
			"title":         br.PR.Title,
			"state":         br.PR.State,
			"author":        br.PR.Author,
			"base":          br.PR.Base,
			"head":          br.PR.Head,
			"url":           br.PR.URL,
			"additions":     br.PR.Additions,
			"deletions":     br.PR.Deletions,
			"changed_files": br.PR.ChangedFiles,
		},
		"changed_files": changedFiles,
		"impact_areas":  areas,
		"dependencies":  deps,
		"risk_score":    br.RiskScore,
		"risk_level":    br.RiskLevel,
		"summary":       br.Summary,
		"stats": map[string]interface{}{
			"total_files":        br.Stats.TotalFiles,
			"total_additions":    br.Stats.TotalAdditions,
			"total_deletions":    br.Stats.TotalDeletions,
			"by_category":        br.Stats.ByCategory,
			"by_status":          br.Stats.ByStatus,
			"language_breakdown": br.Stats.LanguageBreakdown,
		},
		"file_tree": convertTree(br.FileTree),
	}, nil
}

// resolveGitHubClient returns the GitHub client for the given instance name, or first available.
func (a *App) resolveGitHubClient(instanceName string) *gitclient.Client {
	if instanceName != "" {
		if gc, ok := a.gitClients[instanceName]; ok && gc != nil && gc.Available() {
			return gc
		}
	}
	return a.firstGitHubClient()
}

// GitHubGetInstances returns the list of configured GitHub instance names with repos.
func (a *App) GitHubGetInstances() []map[string]interface{} {
	var instances []map[string]interface{}
	for _, cfg := range a.cfg.AllGitHubConfigs() {
		if gc, ok := a.gitClients[cfg.Name]; ok && gc != nil && gc.Available() {
			instances = append(instances, map[string]interface{}{
				"name": cfg.Name,
				"repo": cfg.Repo,
			})
		}
	}
	return instances
}

// GitHubListPRsOnInstance lists PRs for a specific GitHub instance.
func (a *App) GitHubListPRsOnInstance(instanceName, repo, state string, limit int) ([]map[string]interface{}, error) {
	gc := a.resolveGitHubClient(instanceName)
	if gc == nil {
		return nil, fmt.Errorf("GitHub client not configured")
	}
	prs, err := gc.ListPullRequests(a.ctx, repo, state, limit)
	if err != nil {
		return nil, err
	}
	return ghPRsToMaps(prs), nil
}

// GitHubListAllPRs returns open PRs across ALL configured GitHub repos/instances.
func (a *App) GitHubListAllPRs(state string, limit int) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for _, cfg := range a.cfg.AllGitHubConfigs() {
		gc, ok := a.gitClients[cfg.Name]
		if !ok || gc == nil || !gc.Available() {
			continue
		}
		prs, err := gc.ListPullRequests(a.ctx, cfg.Repo, state, limit)
		if err != nil {
			continue
		}
		for _, pr := range prs {
			m := ghPRToMap(pr)
			m["instance"] = cfg.Name
			m["repo"] = cfg.Repo
			all = append(all, m)
		}
	}
	return all, nil
}

// GitHubListAllIssues returns open issues across ALL configured GitHub repos/instances.
func (a *App) GitHubListAllIssues(state string, limit int) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for _, cfg := range a.cfg.AllGitHubConfigs() {
		gc, ok := a.gitClients[cfg.Name]
		if !ok || gc == nil || !gc.Available() {
			continue
		}
		issues, err := gc.ListIssues(a.ctx, cfg.Repo, state, limit)
		if err != nil {
			continue
		}
		for _, iss := range issues {
			m := map[string]interface{}{
				"number":   iss.Number,
				"title":    iss.Title,
				"state":    iss.State,
				"author":   iss.Author,
				"labels":   iss.Labels,
				"url":      iss.URL,
				"instance": cfg.Name,
				"repo":     cfg.Repo,
			}
			all = append(all, m)
		}
	}
	return all, nil
}

// GitHubGetAllRecentCommits returns recent commits across ALL configured repos.
func (a *App) GitHubGetAllRecentCommits(count int) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for _, cfg := range a.cfg.AllGitHubConfigs() {
		gc, ok := a.gitClients[cfg.Name]
		if !ok || gc == nil || !gc.Available() {
			continue
		}
		commits, err := gc.GetRecentCommits(a.ctx, cfg.Repo, "", count)
		if err != nil {
			continue
		}
		for _, c := range commits {
			m := map[string]interface{}{
				"sha":      c.SHA,
				"message":  c.Message,
				"author":   c.Author,
				"date":     c.Date,
				"url":      c.URL,
				"instance": cfg.Name,
				"repo":     cfg.Repo,
			}
			all = append(all, m)
		}
	}
	return all, nil
}

func ghPRToMap(pr gitclient.PullRequest) map[string]interface{} {
	return map[string]interface{}{
		"number": pr.Number,
		"title":  pr.Title,
		"state":  pr.State,
		"author": pr.Author,
		"base":   pr.Base,
		"head":   pr.Head,
		"url":    pr.URL,
	}
}

func ghPRsToMaps(prs []gitclient.PullRequest) []map[string]interface{} {
	out := make([]map[string]interface{}, len(prs))
	for i, pr := range prs {
		out[i] = ghPRToMap(pr)
	}
	return out
}

// ===================== Discovery / Metadata =====================

// DiscoverDatabase connects to each configured DB, introspects schema, and caches the result.
// Uses only information_schema queries — no data is read. One connection at a time.
func (a *App) DiscoverDatabase(connectionName string) (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	meta := &discovery.DatabaseMeta{}

	if len(a.cfg.Database.Connections) == 0 {
		return nil, fmt.Errorf("no database connections configured — add one in Settings → Database")
	}

	var lastErr error

	for _, conn := range a.cfg.Database.Connections {
		if connectionName != "" && conn.Name != connectionName {
			continue
		}

		// Resolve password from vault
		password := ""
		if a.credStore != nil && conn.PassRef != "" {
			ref := conn.PassRef
			if strings.HasPrefix(ref, "vault:") {
				ref = strings.TrimPrefix(ref, "vault:")
			}
			val, err := a.credStore.Get(ref, "discovery")
			if err == nil {
				password = string(val)
			}
		}

		// Resolve legacy DSN from vault
		legacyDSN := ""
		if a.credStore != nil && conn.DSNRef != "" {
			ref := conn.DSNRef
			if strings.HasPrefix(ref, "vault:") {
				ref = strings.TrimPrefix(ref, "vault:")
			}
			val, err := a.credStore.Get(ref, "discovery")
			if err == nil {
				legacyDSN = string(val)
			}
		}

		dsn := dbdrivers.BuildDSN(conn.Driver, conn.Host, conn.Port, conn.Username, password, conn.Database, conn.SSLMode, conn.FilePath, conn.CAFile, legacyDSN)
		if dsn == "" {
			lastErr = fmt.Errorf("could not build DSN for %q — check host/port/database fields", conn.Name)
			continue
		}

		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		cm, err := discovery.DiscoverDatabase(ctx, conn, dsn)
		cancel()
		if err != nil {
			lastErr = err
			runtime.EventsEmit(a.ctx, "discovery:error", map[string]string{
				"source": "database",
				"name":   conn.Name,
				"error":  err.Error(),
			})
			continue
		}
		meta.Connections = append(meta.Connections, *cm)
	}

	if len(meta.Connections) == 0 && lastErr != nil {
		return nil, fmt.Errorf("database discovery failed: %w", lastErr)
	}

	a.discoveryMgr.SetDatabase(meta)
	runtime.EventsEmit(a.ctx, "discovery:database", meta)

	return map[string]interface{}{
		"connections": len(meta.Connections),
		"discovered":  meta.DiscoveredAt.Format(time.RFC3339),
	}, nil
}

// resolveDBDSN builds a DSN string for a named database connection, resolving vault secrets.
func (a *App) resolveDBDSN(connName string) (config.DBConnection, string, error) {
	var conn config.DBConnection
	found := false
	for _, c := range a.cfg.Database.Connections {
		if c.Name == connName {
			conn = c
			found = true
			break
		}
	}
	if !found {
		return conn, "", fmt.Errorf("connection %q not found", connName)
	}

	password := ""
	if a.credStore != nil && conn.PassRef != "" {
		ref := conn.PassRef
		if strings.HasPrefix(ref, "vault:") {
			ref = strings.TrimPrefix(ref, "vault:")
		}
		if val, err := a.credStore.Get(ref, "discovery"); err == nil {
			password = string(val)
		}
	}
	legacyDSN := ""
	if a.credStore != nil && conn.DSNRef != "" {
		ref := conn.DSNRef
		if strings.HasPrefix(ref, "vault:") {
			ref = strings.TrimPrefix(ref, "vault:")
		}
		if val, err := a.credStore.Get(ref, "discovery"); err == nil {
			legacyDSN = string(val)
		}
	}

	dsn := dbdrivers.BuildDSN(conn.Driver, conn.Host, conn.Port, conn.Username, password, conn.Database, conn.SSLMode, conn.FilePath, conn.CAFile, legacyDSN)
	if dsn == "" {
		return conn, "", fmt.Errorf("could not build DSN for %q", connName)
	}
	return conn, dsn, nil
}

// DiscoverDatabaseSchemas discovers schemas (namespaces) for a named connection.
// Step 1 of lazy discovery — returns schema names and table counts, no column data.
func (a *App) DiscoverDatabaseSchemas(connectionName string) (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	conn, dsn, err := a.resolveDBDSN(connectionName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[discovery] resolveDBDSN failed for %q: %v\n", connectionName, err)
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "[discovery] DiscoverDatabaseSchemas: conn=%q driver=%s host=%s passRef=%q caFile=%q\n",
		connectionName, conn.Driver, conn.Host, conn.PassRef, conn.CAFile)

	ctx, cancel := context.WithTimeout(a.ctx, 120*time.Second)
	defer cancel()

	cm, err := discovery.DiscoverDatabaseSchemas(ctx, conn, dsn)
	if err != nil {
		return nil, fmt.Errorf("schema discovery failed for %s: %w", connectionName, err)
	}

	a.discoveryMgr.UpsertDBConnection(*cm)
	runtime.EventsEmit(a.ctx, "discovery:database:schemas", cm)

	schemaNames := make([]string, len(cm.Schemas))
	for i, s := range cm.Schemas {
		schemaNames[i] = s.Name
	}

	return map[string]interface{}{
		"connection": connectionName,
		"schemas":    schemaNames,
		"count":      len(cm.Schemas),
	}, nil
}

// DiscoverDatabaseTables discovers tables and columns for a specific schema in a connection.
// Step 2 of lazy discovery — triggered when user expands a schema node.
func (a *App) DiscoverDatabaseTables(connectionName, schemaName string) (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	conn, dsn, err := a.resolveDBDSN(connectionName)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(a.ctx, 120*time.Second)
	defer cancel()

	tables, err := discovery.DiscoverDatabaseTables(ctx, conn, dsn, schemaName)
	if err != nil {
		return nil, fmt.Errorf("table discovery failed for %s.%s: %w", connectionName, schemaName, err)
	}

	a.discoveryMgr.UpsertDBSchemaTables(connectionName, schemaName, tables)
	runtime.EventsEmit(a.ctx, "discovery:database:tables", map[string]interface{}{
		"connection": connectionName,
		"schema":     schemaName,
		"tables":     tables,
	})

	tableNames := make([]string, len(tables))
	for i, t := range tables {
		tableNames[i] = t.Name
	}

	return map[string]interface{}{
		"connection": connectionName,
		"schema":     schemaName,
		"tables":     tableNames,
		"count":      len(tables),
	}, nil
}

// DiscoverK8sNamespace discovers resources in a single K8s namespace and caches the result.
func (a *App) DiscoverK8sNamespace(namespace string) (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}
	if a.kubectlRunner == nil || !a.kubectlRunner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}

	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()

	nsMeta, err := discovery.DiscoverNamespace(ctx, a.kubectlRunner, namespace)
	if err != nil {
		return nil, err
	}

	a.discoveryMgr.UpsertNamespace(a.kubectlRunner.GetCurrentContext(), *nsMeta)
	runtime.EventsEmit(a.ctx, "discovery:kubernetes", nsMeta)

	return map[string]interface{}{
		"namespace":   nsMeta.Name,
		"pods":        nsMeta.PodCount,
		"deployments": len(nsMeta.Deployments),
		"services":    len(nsMeta.Services),
		"configmaps":  len(nsMeta.ConfigMaps),
	}, nil
}

// DiscoverGitHub gathers repo metadata (branches, PR count, issues) for configured repos.
func (a *App) DiscoverGitHub(repos []string) (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	// Rebuild clients fresh
	a.gitClients = a.freshGitHubClients()
	if a.chatOrch != nil {
		a.chatOrch.SetGitHubMap(a.gitClients)
	}

	if len(a.gitClients) == 0 {
		return nil, fmt.Errorf("no GitHub clients configured — set API URL, repo, and PAT in Settings")
	}

	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()

	// Discover from all instances, collecting repos
	var allRepos []discovery.RepoMeta
	for name, client := range a.gitClients {
		if client == nil || !client.Available() {
			continue
		}
		clientRepos := repos
		// If no repos specified, use the default from each instance's config
		if len(clientRepos) == 0 {
			for _, gc := range a.cfg.AllGitHubConfigs() {
				if gc.Name == name && gc.Repo != "" {
					clientRepos = []string{gc.Repo}
					break
				}
			}
		}
		if len(clientRepos) == 0 {
			continue
		}
		meta, err := discovery.DiscoverGitHub(ctx, client, clientRepos)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DiscoverGitHub] instance %q: %v\n", name, err)
			continue
		}
		allRepos = append(allRepos, meta.Repos...)
	}

	combined := &discovery.GitHubMeta{
		Repos:        allRepos,
		DiscoveredAt: time.Now(),
	}
	a.discoveryMgr.SetGitHub(combined)
	runtime.EventsEmit(a.ctx, "discovery:github", combined)

	return map[string]interface{}{
		"repos":      len(combined.Repos),
		"discovered": combined.DiscoveredAt.Format(time.RFC3339),
	}, nil
}

// DiscoverJira gathers project metadata — projects, issue types, statuses, open counts.
func (a *App) DiscoverJira() (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	a.jiraClients = a.freshJiraClients()
	if a.chatOrch != nil {
		a.chatOrch.SetJiraMap(a.jiraClients)
	}

	if len(a.jiraClients) == 0 {
		return nil, fmt.Errorf("Jira not configured — set URL, username, and API key in Settings")
	}

	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()

	var allProjects []discovery.JiraProjectMeta
	for name, client := range a.jiraClients {
		if client == nil || !client.Available() {
			continue
		}
		projectKey := ""
		for _, jc := range a.cfg.AllJiraConfigs() {
			if jc.Name == name {
				projectKey = jc.ProjectKey
				break
			}
		}
		fmt.Fprintf(os.Stderr, "[DiscoverJira] instance %q projectKey=%q\n", name, projectKey)
		meta, err := discovery.DiscoverJira(ctx, client, projectKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DiscoverJira] instance %q error: %v\n", name, err)
			continue
		}
		allProjects = append(allProjects, meta.Projects...)
	}

	combined := &discovery.JiraMeta{
		Projects:     allProjects,
		DiscoveredAt: time.Now(),
	}
	a.discoveryMgr.SetJira(combined)
	runtime.EventsEmit(a.ctx, "discovery:jira", combined)

	return map[string]interface{}{
		"projects":   len(combined.Projects),
		"discovered": combined.DiscoveredAt.Format(time.RFC3339),
	}, nil
}

// DiscoverConfluence gathers space metadata — spaces and page counts.
func (a *App) DiscoverConfluence() (map[string]interface{}, error) {
	if a.discoveryMgr == nil {
		return nil, fmt.Errorf("discovery manager not initialized")
	}

	a.confluClients = a.freshConfluenceClients()
	if a.chatOrch != nil {
		a.chatOrch.SetConfluenceMap(a.confluClients)
	}

	if len(a.confluClients) == 0 {
		return nil, fmt.Errorf("Confluence not configured — set Confluence URL and credentials in Settings")
	}

	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()

	var allSpaces []discovery.SpaceMeta
	for name, client := range a.confluClients {
		if client == nil || !client.Available() {
			continue
		}
		meta, err := discovery.DiscoverConfluence(ctx, client)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DiscoverConfluence] instance %q error: %v\n", name, err)
			continue
		}
		allSpaces = append(allSpaces, meta.Spaces...)
	}

	combined := &discovery.ConfluenceMeta{
		Spaces:       allSpaces,
		DiscoveredAt: time.Now(),
	}
	a.discoveryMgr.SetConfluence(combined)
	runtime.EventsEmit(a.ctx, "discovery:confluence", combined)

	return map[string]interface{}{
		"spaces":     len(combined.Spaces),
		"discovered": combined.DiscoveredAt.Format(time.RFC3339),
	}, nil
}

// GetDiscoverySnapshot returns the full cached discovery metadata.
func (a *App) GetDiscoverySnapshot() map[string]interface{} {
	if a.discoveryMgr == nil {
		return nil
	}
	snap := a.discoveryMgr.GetSnapshot()
	result := map[string]interface{}{}
	if snap.Database != nil {
		result["database"] = snap.Database
	}
	if snap.Kubernetes != nil {
		result["kubernetes"] = snap.Kubernetes
	}
	if snap.GitHub != nil {
		result["github"] = snap.GitHub
	}
	if snap.Jira != nil {
		result["jira"] = snap.Jira
	}
	if snap.Confluence != nil {
		result["confluence"] = snap.Confluence
	}
	return result
}

// ===================== Test Connections =====================

// TestDBConnection tests connectivity to a database using the provided connection fields.
func (a *App) TestDBConnection(connMap map[string]interface{}) (map[string]interface{}, error) {
	driver, _ := connMap["driver"].(string)
	host, _ := connMap["host"].(string)
	username, _ := connMap["username"].(string)
	password, _ := connMap["password"].(string)
	database, _ := connMap["database"].(string)
	sslMode, _ := connMap["ssl_mode"].(string)
	caFile, _ := connMap["ca_file"].(string)
	filePath, _ := connMap["file_path"].(string)
	passRef, _ := connMap["pass_ref"].(string)
	dsnRef, _ := connMap["dsn_ref"].(string)

	// Port can arrive as float64 (JSON number) or string
	port := 0
	switch v := connMap["port"].(type) {
	case float64:
		port = int(v)
	case string:
		fmt.Sscanf(v, "%d", &port)
	}

	// Resolve password from vault if passRef is set and direct password is empty
	if password == "" && passRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(passRef, "test_connection")
		if err == nil {
			password = string(val)
		}
	}

	// Resolve legacy DSN from vault
	legacyDSN := ""
	if dsnRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(dsnRef, "test_connection")
		if err == nil {
			legacyDSN = string(val)
		}
	}

	dsn := dbdrivers.BuildDSN(driver, host, port, username, password, database, sslMode, filePath, caFile, legacyDSN)
	if dsn == "" {
		return nil, fmt.Errorf("cannot build connection string — fill in host, username, password, and database")
	}

	info, ok := dbdrivers.SupportedDrivers[driver]
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s", driver)
	}

	db, err := sql.Open(info.DriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()

	start := time.Now()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping failed: %w", err)
	}
	elapsed := time.Since(start)

	var tableCount int
	if info.CountTablesIn != "" && database != "" {
		row := db.QueryRowContext(ctx, info.CountTablesIn, database)
		_ = row.Scan(&tableCount)
	} else {
		row := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+info.ListTables+") t")
		_ = row.Scan(&tableCount)
	}

	return map[string]interface{}{
		"status":     "connected",
		"latency_ms": elapsed.Milliseconds(),
		"driver":     info.Name,
		"tables":     tableCount,
	}, nil
}

// chatDBOpenConn resolves credentials and opens a DB connection for a named connection.
func (a *App) chatDBOpenConn(connName string) (*sql.DB, dbdrivers.DriverInfo, error) {
	var conn *config.DBConnection
	for i := range a.cfg.Database.Connections {
		if a.cfg.Database.Connections[i].Name == connName {
			conn = &a.cfg.Database.Connections[i]
			break
		}
	}
	if conn == nil {
		return nil, dbdrivers.DriverInfo{}, fmt.Errorf("connection %q not found", connName)
	}

	info, ok := dbdrivers.SupportedDrivers[conn.Driver]
	if !ok {
		return nil, dbdrivers.DriverInfo{}, fmt.Errorf("unsupported driver: %s", conn.Driver)
	}

	password := ""
	if a.credStore != nil && conn.PassRef != "" {
		if val, err := a.credStore.Get(conn.PassRef, "chat"); err == nil {
			password = string(val)
		}
	}
	legacyDSN := ""
	if a.credStore != nil && conn.DSNRef != "" {
		if val, err := a.credStore.Get(conn.DSNRef, "chat"); err == nil {
			legacyDSN = string(val)
		}
	}

	dsn := dbdrivers.BuildDSN(conn.Driver, conn.Host, conn.Port, conn.Username, password, conn.Database, conn.SSLMode, conn.FilePath, conn.CAFile, legacyDSN)
	if dsn == "" {
		return nil, info, fmt.Errorf("cannot build connection string for %s", connName)
	}

	db, err := sql.Open(info.DriverName, dsn)
	if err != nil {
		return nil, info, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, info, nil
}

// dbValStr converts a database/sql scanned value to a string, handling []byte properly.
func dbValStr(v interface{}) string {
	switch val := v.(type) {
	case []byte:
		return string(val)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", val)
	}
}

// chatDBSchema returns table names and columns for a named connection.
func (a *App) chatDBSchema(connName string) ([]map[string]interface{}, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}

	rows, err := db.QueryContext(ctx, info.ListTables)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()

	var result []map[string]interface{}
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err != nil {
			continue
		}
		// Get columns for this table
		var colRows *sql.Rows
		switch {
		case info.SchemaPlaceholder == "$1" || info.SchemaPlaceholder == ":1":
			colRows, err = db.QueryContext(ctx, info.ListSchema, tableName)
		case info.SchemaPlaceholder == "%s":
			colRows, err = db.QueryContext(ctx, strings.Replace(info.ListSchema, "%s", tableName, 1))
		default:
			err = fmt.Errorf("unknown placeholder")
		}
		cols := ""
		if err == nil && colRows != nil {
			var colNames []string
			cnames, _ := colRows.Columns()
			for colRows.Next() {
				vals := make([]interface{}, len(cnames))
				ptrs := make([]interface{}, len(cnames))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if colRows.Scan(ptrs...) == nil && len(vals) > 0 {
					colName := dbValStr(vals[0])
					dtype := ""
					if len(vals) > 1 {
						dtype = dbValStr(vals[1])
					}
					if dtype != "" {
						colNames = append(colNames, colName+" "+dtype)
					} else {
						colNames = append(colNames, colName)
					}
				}
			}
			colRows.Close()
			cols = strings.Join(colNames, ", ")
		}
		result = append(result, map[string]interface{}{
			"table":   tableName,
			"columns": cols,
		})
	}
	return result, rows.Err()
}

// chatDBQuery executes a read-only SELECT query against a named connection.
func (a *App) chatDBQuery(connName, query string) ([]map[string]interface{}, error) {
	// Safety: only allow SELECT / WITH
	qUpper := strings.ToUpper(strings.TrimSpace(query))
	if !strings.HasPrefix(qUpper, "SELECT") && !strings.HasPrefix(qUpper, "WITH") {
		return nil, fmt.Errorf("only SELECT queries are allowed")
	}

	db, _, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	colNames, _ := rows.Columns()
	var result []map[string]interface{}

	for rows.Next() {
		if len(result) >= 50 { // hard cap
			break
		}
		vals := make([]interface{}, len(colNames))
		ptrs := make([]interface{}, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		row := make(map[string]interface{}, len(colNames))
		for i, col := range colNames {
			switch v := vals[i].(type) {
			case []byte:
				row[col] = string(v)
			default:
				row[col] = v
			}
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// ── Data Explorer: Safe DB Queries with Guardrails ──────────────────────────

// ListDBConnections returns the configured database connections (names & drivers, no secrets).
func (a *App) ListDBConnections() []map[string]interface{} {
	var result []map[string]interface{}
	for _, conn := range a.cfg.Database.Connections {
		result = append(result, map[string]interface{}{
			"name":     conn.Name,
			"driver":   conn.Driver,
			"host":     conn.Host,
			"port":     conn.Port,
			"database": conn.Database,
		})
	}
	return result
}

// ListDBSchemas returns the available schemas for a connection.
func (a *App) ListDBSchemas(connName string) ([]string, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return discovery.ListSchemas(a.ctx, db, info)
}

// ListDBTables returns table names for a connection, optionally filtered by schema.
func (a *App) ListDBTables(connName, schemaName string) ([]string, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return discovery.ListTables(a.ctx, db, info, schemaName)
}

// DescribeDBTable returns column metadata for a specific table.
func (a *App) DescribeDBTable(connName, tableName, schemaName string) ([]map[string]interface{}, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return discovery.DescribeTable(a.ctx, db, info, tableName, schemaName)
}

// RunSafeQuery executes a read-only query with guardrails (validation, row limits, timeout).
func (a *App) RunSafeQuery(connName, query string, maxRows int) (map[string]interface{}, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	g := discovery.DefaultGuardrails()
	if maxRows > 0 && maxRows <= 1000 {
		g.MaxRows = maxRows
	}

	result, err := discovery.ExecuteSafeQuery(a.ctx, db, info, query, g)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"columns":     result.Columns,
		"rows":        result.Rows,
		"rowCount":    result.RowCount,
		"truncated":   result.Truncated,
		"executionMs": result.ExecutionMs,
		"warnings":    result.Warnings,
		"query":       result.Query,
	}, nil
}

// ── Data Explorer: Code Search & Browse ─────────────────────────────────────

// SearchRepoCode searches for code in a GitHub repo using the Code Search API.
func (a *App) SearchRepoCode(repo, query string, page int) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil || !gc.Available() {
		return nil, fmt.Errorf("GitHub not configured")
	}
	results, total, err := gc.SearchCode(a.ctx, repo, query, page, 30)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]interface{}, 0, len(results))
	for _, r := range results {
		items = append(items, map[string]interface{}{
			"name":       r.Name,
			"path":       r.Path,
			"sha":        r.SHA,
			"htmlUrl":    r.HTMLURL,
			"repository": r.Repository,
			"score":      r.Score,
			"textMatch":  r.TextMatch,
		})
	}
	return map[string]interface{}{
		"items":      items,
		"totalCount": total,
		"page":       page,
	}, nil
}

// SearchRepoFiles searches for files by name pattern in a repo.
func (a *App) SearchRepoFiles(repo, filename string) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil || !gc.Available() {
		return nil, fmt.Errorf("GitHub not configured")
	}
	results, total, err := gc.SearchFiles(a.ctx, repo, filename, 50)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]interface{}, 0, len(results))
	for _, r := range results {
		items = append(items, map[string]interface{}{
			"name":    r.Name,
			"path":    r.Path,
			"sha":     r.SHA,
			"htmlUrl": r.HTMLURL,
		})
	}
	return map[string]interface{}{
		"items":      items,
		"totalCount": total,
	}, nil
}

// BrowseRepoTree returns the file/directory tree for a path in a repo.
func (a *App) BrowseRepoTree(repo, path, ref string) ([]map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil || !gc.Available() {
		return nil, fmt.Errorf("GitHub not configured")
	}
	entries, err := gc.GetRepoTree(a.ctx, repo, ref, path)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, 0, len(entries))
	for _, e := range entries {
		result = append(result, map[string]interface{}{
			"path": e.Path,
			"type": e.Type,
			"sha":  e.SHA,
			"size": e.Size,
		})
	}
	return result, nil
}

// GetRepoFileContent retrieves the content of a file from a repo.
func (a *App) GetRepoFileContent(repo, path, ref string) (map[string]interface{}, error) {
	gc := a.firstGitHubClient()
	if gc == nil || !gc.Available() {
		return nil, fmt.Errorf("GitHub not configured")
	}
	fc, err := gc.GetFileContents(a.ctx, repo, path, ref)
	if err != nil {
		return nil, err
	}
	// Decode base64 content
	content := fc.Content
	if decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content, "\n", "")); err == nil {
		content = string(decoded)
	}
	return map[string]interface{}{
		"name":    fc.Name,
		"path":    fc.Path,
		"content": content,
		"sha":     fc.SHA,
		"size":    fc.Size,
	}, nil
}

// ── Data Explorer AI Features ───────────────────────────────────────────────

// AIGenerateSQL generates a SQL query from a natural-language description.
// It gathers schema context (table names + columns for the selected schema/connection)
// so the LLM produces accurate, runnable SQL.
func (a *App) AIGenerateSQL(connName, schemaName, description string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if description == "" {
		return "", fmt.Errorf("provide a description of the query you need")
	}

	// Gather schema context
	schemaCtx := a.buildDBSchemaContext(connName, schemaName)

	system := `You are an expert SQL assistant. Given a database schema and a natural-language request,
generate a single, correct, read-only SQL query. Rules:
- Only SELECT statements (never INSERT, UPDATE, DELETE, DROP, ALTER, etc.)
- Include a LIMIT clause (default 100) unless the user specifies otherwise
- Use the exact table and column names from the provided schema
- Add brief SQL comments explaining non-obvious logic
- If the schema doesn't contain enough info, state what's missing
Return ONLY the SQL query in a code block.`

	user := fmt.Sprintf("### Database Schema:\n%s\n\n### Request:\n%s", schemaCtx, description)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI query generation failed: %w", err)
	}
	return resp.Content, nil
}

// AIExplainQuery explains what a SQL query does in plain language.
func (a *App) AIExplainQuery(query string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if query == "" {
		return "", fmt.Errorf("provide a query to explain")
	}

	system := `You are an expert SQL analyst. Explain the provided SQL query clearly and concisely.
Structure your response:
**Purpose**: What the query does in one sentence.
**Breakdown**: Step-by-step explanation of each clause.
**Performance Notes**: Any potential performance concerns (missing indexes, full table scans, etc.).
Keep it concise and helpful for developers.`

	resp, err := a.llmClient.Complete(a.ctx, system, "Explain this SQL query:\n```sql\n"+query+"\n```")
	if err != nil {
		return "", fmt.Errorf("AI explain failed: %w", err)
	}
	return resp.Content, nil
}

// AIAnalyzeResults analyzes query results for patterns and insights.
func (a *App) AIAnalyzeResults(query, resultsJSON string, rowCount int) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	system := `You are a data analyst expert. Analyze the provided query and its result set.
Provide:
**Summary**: What the data shows at a high level.
**Patterns**: Notable patterns, trends, or distributions in the data.
**Anomalies**: Any outliers or unexpected values.
**Recommendations**: Actionable insights or follow-up queries to investigate further.
Be specific — reference actual values and columns from the data.`

	user := fmt.Sprintf("Query: %s\n\nResults (%d rows):\n%s", query, rowCount, resultsJSON)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI analysis failed: %w", err)
	}
	return resp.Content, nil
}

// AIAnalyzeSchema analyzes a table's schema for optimization and design issues.
func (a *App) AIAnalyzeSchema(connName, tableName, schemaName, columnsJSON string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	system := `You are a database design expert. Analyze the provided table schema.
Provide:
**Overview**: What this table likely stores and its role.
**Design Assessment**: Data types, naming conventions, nullable fields.
**Optimization Suggestions**: Index recommendations, type improvements, normalization issues.
**Security Notes**: Any sensitive-looking columns (PII, credentials) that might need encryption or masking.
**Sample Queries**: 2-3 useful queries for this table.
Be concise and actionable.`

	driver := ""
	for _, conn := range a.cfg.Database.Connections {
		if conn.Name == connName {
			driver = conn.Driver
			break
		}
	}

	user := fmt.Sprintf("Database: %s (%s)\nTable: %s\nSchema: %s\n\nColumns:\n%s",
		connName, driver, tableName, schemaName, columnsJSON)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI schema analysis failed: %w", err)
	}
	return resp.Content, nil
}

// AIExplainCode explains a code snippet from the code search.
func (a *App) AIExplainCode(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to explain")
	}

	system := `You are a senior software engineer. Explain the provided code clearly and concisely.
Structure your response:
**Purpose**: What this code does in one sentence.
**Key Components**: Main functions, classes, patterns used.
**Logic Flow**: How the code executes step by step.
**Notable Points**: Design patterns, potential issues, or noteworthy techniques.
Keep it concise. Tailor the explanation to the programming language.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Explain this code from file \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI explain failed: %w", err)
	}
	return resp.Content, nil
}

// AIOptimizeQuery suggests optimizations for a SQL query.
func (a *App) AIOptimizeQuery(connName, schemaName, query string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if query == "" {
		return "", fmt.Errorf("provide a query to optimize")
	}

	schemaCtx := a.buildDBSchemaContext(connName, schemaName)

	system := `You are an expert SQL performance tuner. Analyze the query and suggest optimizations.
Provide:
**Current Analysis**: What the query does and potential bottlenecks.
**Optimized Query**: An improved version of the query (if applicable).
**Index Recommendations**: Indexes that would help this query.
**Explanation**: Why each change improves performance.
Return the optimized query in a code block.`

	user := fmt.Sprintf("### Database Schema:\n%s\n\n### Query to Optimize:\n```sql\n%s\n```", schemaCtx, query)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI optimization failed: %w", err)
	}
	return resp.Content, nil
}

// buildDBSchemaContext gathers table+column info for AI context.
func (a *App) buildDBSchemaContext(connName, schemaName string) string {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return "(could not connect to database)"
	}
	defer db.Close()

	tables, err := discovery.ListTables(a.ctx, db, info, schemaName)
	if err != nil || len(tables) == 0 {
		return "(no tables found)"
	}

	var sb strings.Builder
	for _, conn := range a.cfg.Database.Connections {
		if conn.Name == connName {
			fmt.Fprintf(&sb, "Driver: %s\n", conn.Driver)
			break
		}
	}
	if schemaName != "" {
		fmt.Fprintf(&sb, "Schema: %s\n", schemaName)
	}
	sb.WriteString("Tables:\n")

	// Limit to first 30 tables to stay within token budget
	limit := len(tables)
	if limit > 30 {
		limit = 30
	}
	for _, t := range tables[:limit] {
		cols, err := discovery.DescribeTable(a.ctx, db, info, t, schemaName)
		if err != nil {
			fmt.Fprintf(&sb, "  %s (could not describe)\n", t)
			continue
		}
		fmt.Fprintf(&sb, "  %s (", t)
		for i, col := range cols {
			name := ""
			dtype := ""
			for k, v := range col {
				switch strings.ToLower(k) {
				case "column_name", "field":
					name = fmt.Sprint(v)
				case "data_type", "type":
					dtype = fmt.Sprint(v)
				}
			}
			if i > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(&sb, "%s %s", name, dtype)
		}
		sb.WriteString(")\n")
	}
	if len(tables) > 30 {
		fmt.Fprintf(&sb, "  ... and %d more tables\n", len(tables)-30)
	}
	return sb.String()
}

// ExportQueryCSV runs a query and returns results as CSV text.
func (a *App) ExportQueryCSV(connName, query string, maxRows int) (string, error) {
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return "", err
	}
	defer db.Close()

	g := discovery.DefaultGuardrails()
	if maxRows > 0 && maxRows <= 5000 {
		g.MaxRows = maxRows
	}

	result, err := discovery.ExecuteSafeQuery(a.ctx, db, info, query, g)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	// Header
	for i, col := range result.Columns {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(csvEscape(col))
	}
	sb.WriteString("\n")
	// Rows
	for _, row := range result.Rows {
		for i, col := range result.Columns {
			if i > 0 {
				sb.WriteString(",")
			}
			val := ""
			if v, ok := row[col]; ok && v != nil {
				val = fmt.Sprint(v)
			}
			sb.WriteString(csvEscape(val))
		}
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// csvEscape wraps a value in quotes if it contains commas, quotes, or newlines.
func csvEscape(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
	}
	return s
}

// ── Data Explorer: Extended AI Features ─────────────────────────────────────

// AIReviewCode performs an AI code review for bugs, security issues, and best practices.
func (a *App) AIReviewCode(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to review")
	}

	system := `You are a senior code reviewer. Perform a thorough code review of the provided code.
Structure your response:
**Summary**: Brief overview of code quality (1-2 sentences).
**Bugs & Issues**: Any logic errors, off-by-one errors, null/nil dereferences, race conditions.
**Security Concerns**: Injection risks, hardcoded secrets, unsafe deserialization, path traversal, SSRF.
**Best Practices**: Naming conventions, error handling, DRY violations, complexity issues.
**Suggestions**: Specific, actionable improvements (prioritized by severity).
Rate severity of each finding as 🔴 Critical, 🟡 Warning, or 🔵 Info.
Be specific — reference line numbers or code snippets where applicable.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Review this code from file \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI review failed: %w", err)
	}
	return resp.Content, nil
}

// AIGenerateTests generates test cases for the provided code.
func (a *App) AIGenerateTests(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to generate tests for")
	}

	system := `You are a test engineering expert. Generate comprehensive test cases for the provided code.
Include:
**Test Strategy**: Brief description of the testing approach.
**Test Cases**: Complete, runnable test code covering:
  - Happy path scenarios
  - Edge cases (empty inputs, boundary values, null/nil)
  - Error cases (invalid inputs, failure paths)
  - If applicable: concurrency, performance considerations
Use the appropriate testing framework for the detected language:
  - Go: testing package with table-driven tests
  - JavaScript/TypeScript: Jest or Vitest
  - Python: pytest
  - Java: JUnit 5
  - Other: best-practice framework for that language
Return complete, runnable test code in a code block.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Generate tests for this code from \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI test generation failed: %w", err)
	}
	return resp.Content, nil
}

// AIDocumentCode generates documentation and comments for code.
func (a *App) AIDocumentCode(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to document")
	}

	system := `You are a technical documentation expert. Generate comprehensive documentation for the provided code.
Include:
**Overview**: What this file/module does and its role in the system.
**API Documentation**: For each public function/method/class:
  - Purpose, parameters (with types), return values, exceptions/errors
  - Use the appropriate doc format (GoDoc, JSDoc, Python docstrings, Javadoc)
**Usage Examples**: 2-3 practical usage examples.
**Dependencies**: External packages or services this code depends on.
Return the documented version of the code with inline comments and doc headers in a code block.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Document this code from \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI documentation failed: %w", err)
	}
	return resp.Content, nil
}

// AIFindPatterns identifies design patterns, anti-patterns, and code smells.
func (a *App) AIFindPatterns(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to analyze")
	}

	system := `You are a software architecture expert. Analyze the code for design patterns, anti-patterns, and code smells.
Structure your response:
**Design Patterns Found**: Named patterns in use (Factory, Observer, Strategy, etc.) with location.
**Anti-patterns Detected**: Named anti-patterns (God Object, Spaghetti Code, Shotgun Surgery, etc.).
**Code Smells**: Long methods, deep nesting, magic numbers, duplicate code, feature envy.
**Complexity Analysis**: Cyclomatic complexity assessment, coupling/cohesion evaluation.
**Architecture Notes**: SOLID principle adherence, separation of concerns.
**Refactoring Opportunities**: Specific suggestions to improve the code structure.
Rate each finding by impact: 🔴 High, 🟡 Medium, 🔵 Low.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Analyze patterns in this code from \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI pattern analysis failed: %w", err)
	}
	return resp.Content, nil
}

// AIRefactorSuggestions suggests refactoring improvements with before/after examples.
func (a *App) AIRefactorSuggestions(code, filename string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if code == "" {
		return "", fmt.Errorf("no code to refactor")
	}

	system := `You are a refactoring expert. Suggest concrete refactoring improvements for the provided code.
For each suggestion:
**What**: Name the refactoring technique (Extract Method, Introduce Parameter Object, Replace Conditional with Polymorphism, etc.).
**Why**: What problem it solves (readability, maintainability, testability, performance).
**Before**: Show the relevant code snippet as-is.
**After**: Show the refactored version.
**Impact**: How this improves the codebase.
Prioritize suggestions by ROI (biggest improvement with least risk first).
Provide the fully refactored version of the code at the end in a code block.`

	resp, err := a.llmClient.Complete(a.ctx, system, fmt.Sprintf("Suggest refactoring for this code from \"%s\":\n```\n%s\n```", filename, code))
	if err != nil {
		return "", fmt.Errorf("AI refactoring failed: %w", err)
	}
	return resp.Content, nil
}

// AISuggestIndexes analyzes a query and schema to recommend optimal indexes.
func (a *App) AISuggestIndexes(connName, schemaName, query string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if query == "" {
		return "", fmt.Errorf("provide a query to analyze for index suggestions")
	}

	schemaCtx := a.buildDBSchemaContext(connName, schemaName)

	system := `You are a database performance expert. Analyze the query and schema to recommend optimal indexes.
Provide:
**Query Analysis**: What the query does and its access patterns.
**Recommended Indexes**: Specific CREATE INDEX statements with explanations.
  - Covering indexes for the query
  - Composite index column order rationale
  - Partial/filtered indexes if applicable
**Existing Index Assessment**: Whether current schema likely has useful indexes.
**Expected Impact**: Estimated improvement (e.g., "full table scan → index seek").
**Trade-offs**: Write overhead, storage cost, maintenance considerations.
Return CREATE INDEX statements in code blocks.`

	user := fmt.Sprintf("### Database Schema:\n%s\n\n### Query:\n```sql\n%s\n```", schemaCtx, query)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI index suggestion failed: %w", err)
	}
	return resp.Content, nil
}

// AIGenerateMockData generates INSERT statements with realistic test data for a table.
func (a *App) AIGenerateMockData(connName, tableName, schemaName string, rowCount int) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}
	if tableName == "" {
		return "", fmt.Errorf("provide a table name")
	}

	// Cap row count for safety
	if rowCount <= 0 {
		rowCount = 10
	}
	if rowCount > 50 {
		rowCount = 50
	}

	// Get table schema for context
	db, info, err := a.chatDBOpenConn(connName)
	if err != nil {
		return "", fmt.Errorf("connection error: %w", err)
	}
	defer db.Close()

	cols, err := discovery.DescribeTable(a.ctx, db, info, tableName, schemaName)
	if err != nil {
		return "", fmt.Errorf("describe table: %w", err)
	}
	colJSON, _ := json.Marshal(cols)

	driver := ""
	for _, conn := range a.cfg.Database.Connections {
		if conn.Name == connName {
			driver = conn.Driver
			break
		}
	}

	system := `You are a test data generation expert. Generate realistic INSERT statements for the specified table.
Rules:
- Generate realistic, diverse data (real-sounding names, emails, dates, etc.)
- Respect data types and constraints (NOT NULL, length limits, foreign keys)
- Use the correct SQL dialect for the database driver
- Include a variety of edge cases where appropriate (nulls for nullable columns, max-length strings)
- Format as valid, runnable INSERT statements
Return ONLY the INSERT statements in a SQL code block.`

	user := fmt.Sprintf("Database: %s (driver: %s)\nTable: %s\nSchema: %s\nColumns: %s\n\nGenerate %d rows of realistic test data.",
		connName, driver, tableName, schemaName, string(colJSON), rowCount)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI mock data generation failed: %w", err)
	}
	return resp.Content, nil
}

// AIGenerateERDiagram analyzes schema relationships and generates a Mermaid ER diagram.
func (a *App) AIGenerateERDiagram(connName, schemaName string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	schemaCtx := a.buildDBSchemaContext(connName, schemaName)

	system := `You are a database modeling expert. Analyze the schema and generate a Mermaid ER diagram.
IMPORTANT — use ONLY valid Mermaid erDiagram syntax. Follow this exact format:

` + "```" + `mermaid
erDiagram
    Users {
        int id PK
        varchar name
        varchar email
        timestamp created_at
    }
    Orders {
        int id PK
        int user_id FK
        decimal total
    }
    Users ||--o{ Orders : places
` + "```" + `

Strict rules:
- Entity names MUST be single words (use underscores: Module_Bays not "Module Bays")
- Each attribute line MUST be exactly: type name [PK|FK] — nothing else, no comments, no extra words
- Do NOT use "..." or ellipsis inside entity blocks
- Do NOT add inline comments with // or --
- Do NOT add extra text or labels after PK/FK on attribute lines
- Relationship lines go OUTSIDE entity blocks: TableA ||--o{ TableB : label
- Relationship labels MUST be a single word (use underscores: has_many not "has many")
- Include ALL tables from the schema, do not skip any
- Infer relationships from column names (e.g., user_id column → FK to Users table)
First provide a brief analysis of the schema relationships, then the Mermaid diagram in a mermaid code block.`

	user := fmt.Sprintf("Analyze this database schema and generate an ER diagram:\n\n%s", schemaCtx)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI ER diagram generation failed: %w", err)
	}
	return resp.Content, nil
}

// AIDataLineage traces data flow and relationships across tables in a schema.
func (a *App) AIDataLineage(connName, schemaName, tableName string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	schemaCtx := a.buildDBSchemaContext(connName, schemaName)

	system := `You are a data lineage expert. Analyze the schema and trace data flow for the specified table.
Provide:
**Upstream Sources**: Tables that feed data into this table (via FKs, joins, ETL patterns).
**Downstream Consumers**: Tables that depend on or reference this table.
**Data Flow Diagram**: A Mermaid flowchart showing the data lineage.
**Key Relationships**: FK relationships, join patterns, and data dependencies.
**Impact Analysis**: What would break if this table's schema changed.
Return the Mermaid diagram in a code block with the language marker "mermaid".
Flowchart rules:
- Use "graph LR" or "graph TD" syntax
- Node names MUST be single words or underscored (e.g., user_accounts not "User Accounts")
- Use square brackets for labels: NodeName["Display Label"]
- Do NOT use special characters in node IDs
- Do NOT use "..." or ellipsis`

	user := fmt.Sprintf("Trace data lineage for table \"%s\" in this schema:\n\n%s", tableName, schemaCtx)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI data lineage failed: %w", err)
	}
	return resp.Content, nil
}

// AICompareSchemas compares schemas between two database connections.
func (a *App) AICompareSchemas(conn1, schema1, conn2, schema2 string) (string, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return "", fmt.Errorf("AI not available — configure LLM in settings")
	}

	ctx1 := a.buildDBSchemaContext(conn1, schema1)
	ctx2 := a.buildDBSchemaContext(conn2, schema2)

	system := `You are a database migration expert. Compare two database schemas and identify differences.
Provide:
**Summary**: High-level comparison (table counts, structural similarity).
**Missing Tables**: Tables in one schema but not the other.
**Column Differences**: For shared tables, show column additions, removals, type changes.
**Migration Script**: SQL ALTER statements to migrate from Schema 1 to Schema 2.
**Risk Assessment**: Breaking changes, data loss risks, and compatibility issues.
Return migration SQL in code blocks.`

	user := fmt.Sprintf("### Schema 1 (%s / %s):\n%s\n\n### Schema 2 (%s / %s):\n%s",
		conn1, schema1, ctx1, conn2, schema2, ctx2)

	resp, err := a.llmClient.Complete(a.ctx, system, user)
	if err != nil {
		return "", fmt.Errorf("AI schema comparison failed: %w", err)
	}
	return resp.Content, nil
}

// TestJiraConnection tests connectivity to the Jira instance.
func (a *App) TestJiraConnection(url, username, apiKeyRef, apiKey, jiraType, authMethod string) (map[string]interface{}, error) {
	token := apiKey
	if token == "" && apiKeyRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(apiKeyRef, "test_connection")
		if err == nil {
			token = string(val)
		}
	}
	if url == "" || username == "" || token == "" {
		return nil, fmt.Errorf("fill in Jira URL, username, and API key")
	}

	client := jira.NewClient(config.JiraConfig{
		URL:        url,
		Username:   username,
		Type:       jiraType,
		AuthMethod: authMethod,
	}, token)

	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()

	start := time.Now()
	projects, err := client.GetProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("Jira connection failed: %w", err)
	}

	return map[string]interface{}{
		"status":     "connected",
		"latency_ms": time.Since(start).Milliseconds(),
		"projects":   len(projects),
	}, nil
}

// TestGitHubConnection tests connectivity to the GitHub API.
func (a *App) TestGitHubConnection(apiURL, repo, patRef, pat string) (map[string]interface{}, error) {
	token := pat
	if token == "" && patRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(patRef, "test_connection")
		if err == nil {
			token = string(val)
		}
	}
	if token == "" {
		return nil, fmt.Errorf("fill in a Personal Access Token (or vault ref)")
	}

	client := gitclient.NewClient(config.GitHubConfig{APIURL: apiURL, Repo: repo}, token)

	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()

	start := time.Now()
	info, err := client.GetRepoInfo(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("GitHub connection failed: %w", err)
	}

	return map[string]interface{}{
		"status":      "connected",
		"latency_ms":  time.Since(start).Milliseconds(),
		"repo":        repo,
		"language":    info.Language,
		"open_issues": info.OpenIssues,
	}, nil
}

// TestPrometheusConnection tests connectivity to a Prometheus instance.
func (a *App) TestPrometheusConnection(promURL, apiKeyRef string) (map[string]interface{}, error) {
	if promURL == "" {
		return nil, fmt.Errorf("fill in the Prometheus URL")
	}

	queryURL := strings.TrimRight(promURL, "/") + "/api/v1/status/build"

	req, err := http.NewRequestWithContext(a.ctx, "GET", queryURL, nil)
	if err != nil {
		return nil, err
	}

	if apiKeyRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(apiKeyRef, "test_connection")
		if err == nil && len(val) > 0 {
			req.Header.Set("Authorization", "Bearer "+string(val))
		}
	}

	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 10 * time.Second

	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Prometheus connection failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Prometheus returned %d: %s", resp.StatusCode, string(body))
	}

	return map[string]interface{}{
		"status":     "connected",
		"latency_ms": time.Since(start).Milliseconds(),
	}, nil
}

// TestConfluenceConnection tests connectivity to Confluence.
func (a *App) TestConfluenceConnection(confluenceURL, jiraURL, username, apiKeyRef, apiKey string) (map[string]interface{}, error) {
	token := apiKey
	if token == "" && apiKeyRef != "" && a.credStore != nil {
		val, err := a.credStore.Get(apiKeyRef, "test_connection")
		if err == nil {
			token = string(val)
		}
	}
	if username == "" || token == "" {
		return nil, fmt.Errorf("Confluence uses Jira credentials — fill in username and API key in the Jira section")
	}

	client := confluence.NewClient(confluenceURL, jiraURL, username, token, "")

	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()

	start := time.Now()
	spaces, err := client.GetSpaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("Confluence connection failed: %w", err)
	}

	return map[string]interface{}{
		"status":     "connected",
		"latency_ms": time.Since(start).Milliseconds(),
		"spaces":     len(spaces),
	}, nil
}

// ===================== Chat System =====================

// ChatCreateSession creates a new chat session with the given skills.
func (a *App) ChatCreateSession(skills []string) (*chat.Session, error) {
	if a.chatMgr == nil {
		return nil, fmt.Errorf("chat system not initialized")
	}
	sk := make([]chat.Skill, len(skills))
	for i, s := range skills {
		sk[i] = chat.Skill(s)
	}
	return a.chatMgr.CreateSession(sk), nil
}

// ChatListSessions returns all sessions.
func (a *App) ChatListSessions() []*chat.Session {
	if a.chatMgr == nil {
		return nil
	}
	// Return sessions without full messages for the list view
	sessions := a.chatMgr.ListSessions()
	summaries := make([]*chat.Session, len(sessions))
	for i, s := range sessions {
		summary := *s
		// Include only last message for preview
		if len(summary.Messages) > 0 {
			summary.Messages = summary.Messages[len(summary.Messages)-1:]
		}
		summaries[i] = &summary
	}
	return summaries
}

// ChatGetSession returns a full session with all messages.
func (a *App) ChatGetSession(id string) (*chat.Session, error) {
	if a.chatMgr == nil {
		return nil, fmt.Errorf("chat system not initialized")
	}
	return a.chatMgr.GetSession(id)
}

// ChatDeleteSession removes a session.
func (a *App) ChatDeleteSession(id string) error {
	if a.chatMgr == nil {
		return fmt.Errorf("chat system not initialized")
	}
	return a.chatMgr.DeleteSession(id)
}

// ChatRenameSession changes the title.
func (a *App) ChatRenameSession(id, title string) error {
	if a.chatMgr == nil {
		return fmt.Errorf("chat system not initialized")
	}
	return a.chatMgr.RenameSession(id, title)
}

// ChatUpdateSkills changes the active skills for a session.
func (a *App) ChatUpdateSkills(id string, skills []string) error {
	if a.chatMgr == nil {
		return fmt.Errorf("chat system not initialized")
	}
	sk := make([]chat.Skill, len(skills))
	for i, s := range skills {
		sk[i] = chat.Skill(s)
	}
	return a.chatMgr.UpdateSkills(id, sk)
}

// ChatSendMessage sends a message and returns the assistant response(s).
// mode is "ask", "plan", or "act". model overrides the LLM model for this request.
// providerName selects a named provider profile (empty = use default config).
// attachments are optional file metadata.
func (a *App) ChatSendMessage(sessionID, message, mode, model, providerName string, attachments []chat.Attachment) ([]chat.Message, error) {
	if a.chatMgr == nil || a.chatOrch == nil {
		return nil, fmt.Errorf("chat system not initialized")
	}
	// Use a named provider profile if specified; otherwise require default LLM to be ready.
	if providerName != "" {
		profileClient := a.getProfileClient(providerName)
		if profileClient == nil {
			return nil, fmt.Errorf("provider profile %q not found — check Settings → LLM", providerName)
		}
		a.llmMu.Lock()
		prev := a.chatOrch.SwapLLM(profileClient)
		defer func() {
			a.chatOrch.SwapLLM(prev)
			a.llmMu.Unlock()
		}()
	} else if !a.llmClient.Available() {
		return nil, fmt.Errorf("LLM not configured — set up a provider in Settings → LLM")
	}

	// Build content: include attachment info/text so the LLM knows about them
	content := message
	var imageDataURLs []string
	if len(attachments) > 0 {
		var parts []string
		for _, att := range attachments {
			switch {
			case strings.HasPrefix(att.MimeType, "image/"):
				// Read image as base64 data URL for vision LLMs
				data, err := os.ReadFile(filepath.Clean(att.Path))
				if err == nil && len(data) < 10_000_000 {
					encoded := base64.StdEncoding.EncodeToString(data)
					imageDataURLs = append(imageDataURLs, "data:"+att.MimeType+";base64,"+encoded)
					parts = append(parts, fmt.Sprintf("\n[Attached image: %s]", att.Name))
				} else {
					parts = append(parts, fmt.Sprintf("\n[Attached image: %s (%d bytes, could not read)]", att.Name, att.Size))
				}
			case att.MimeType == "application/pdf":
				// Extract text from PDF
				extracted, err := extractPDFText(att.Path)
				if err == nil && len(extracted) > 0 {
					if len(extracted) > 80_000 {
						extracted = extracted[:80_000] + "\n... (truncated)"
					}
					parts = append(parts, fmt.Sprintf("\n--- Attached PDF: %s ---\n%s\n--- End of %s ---", att.Name, extracted, att.Name))
				} else {
					parts = append(parts, fmt.Sprintf("\n[Attached PDF: %s (%d bytes, text extraction failed)]", att.Name, att.Size))
				}
			case att.MimeType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" ||
				strings.HasSuffix(strings.ToLower(att.Name), ".docx"):
				// Extract text from DOCX
				extracted, err := extractDOCXText(att.Path)
				if err == nil && len(extracted) > 0 {
					if len(extracted) > 80_000 {
						extracted = extracted[:80_000] + "\n... (truncated)"
					}
					parts = append(parts, fmt.Sprintf("\n--- Attached Word document: %s ---\n%s\n--- End of %s ---", att.Name, extracted, att.Name))
				} else {
					parts = append(parts, fmt.Sprintf("\n[Attached Word document: %s (%d bytes, text extraction failed)]", att.Name, att.Size))
				}
			case strings.HasPrefix(att.MimeType, "text/") || att.MimeType == "application/json":
				// Read text-based files and inline them
				data, err := os.ReadFile(filepath.Clean(att.Path))
				if err == nil && len(data) < 100_000 {
					parts = append(parts, fmt.Sprintf("\n--- Attached file: %s ---\n%s\n--- End of %s ---", att.Name, string(data), att.Name))
				} else {
					parts = append(parts, fmt.Sprintf("\n[Attached file: %s (%s, %d bytes)]", att.Name, att.MimeType, att.Size))
				}
			default:
				parts = append(parts, fmt.Sprintf("\n[Attached file: %s (%s, %d bytes)]", att.Name, att.MimeType, att.Size))
			}
		}
		content = message + strings.Join(parts, "")
	}

	// Save user message
	userMsg := chat.Message{
		ID:          uuid.NewString(),
		Role:        "user",
		Content:     content,
		Mode:        chat.Mode(mode),
		Attachments: attachments,
		Timestamp:   time.Now(),
	}
	if err := a.chatMgr.AppendMessage(sessionID, userMsg); err != nil {
		return nil, err
	}

	// Auto-title: if first user message, generate a title
	sess, _ := a.chatMgr.GetSession(sessionID)
	if sess != nil && sess.Title == "New Chat" && len(sess.Messages) == 1 {
		title := message
		if len(title) > 60 {
			title = title[:60] + "…"
		}
		_ = a.chatMgr.RenameSession(sessionID, title)
	}

	var replies []chat.Message

	// Create a cancellable context so the frontend can abort
	ctx, cancel := context.WithCancel(a.ctx)
	a.chatCancelMu.Lock()
	a.chatCancelFn = cancel
	a.chatCancelMu.Unlock()
	defer func() {
		cancel()
		a.chatCancelMu.Lock()
		a.chatCancelFn = nil
		a.chatCancelMu.Unlock()
	}()

	switch chat.Mode(mode) {
	case chat.ModePlan:
		msgs, err := a.chatOrch.Plan(ctx, sessionID, message, model)
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			_ = a.chatMgr.AppendMessage(sessionID, *m)
			replies = append(replies, *m)
		}
	case chat.ModeAct:
		msgs, err := a.chatOrch.React(ctx, sessionID, message, model, imageDataURLs)
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			_ = a.chatMgr.AppendMessage(sessionID, *m)
			replies = append(replies, *m)
		}
	default:
		reply, err := a.chatOrch.Ask(ctx, sessionID, message, model, imageDataURLs)
		if err != nil {
			return nil, err
		}
		_ = a.chatMgr.AppendMessage(sessionID, *reply)
		replies = append(replies, *reply)
	}

	return replies, nil
}

// ChatGetSkills returns all available skills with labels and descriptions.
func (a *App) ChatGetSkills() []chat.SkillInfo {
	return chat.AllSkillInfos()
}

// ChatSetContext updates the resource context overrides for a session (e.g. k8s_namespace, db_connection).
func (a *App) ChatSetContext(sessionID string, ctx map[string]string) error {
	if a.chatMgr == nil {
		return fmt.Errorf("chat not initialized")
	}
	return a.chatMgr.UpdateContext(sessionID, ctx)
}

// ChatGetContext returns the current resource context overrides for a session.
func (a *App) ChatGetContext(sessionID string) map[string]string {
	if a.chatMgr == nil {
		return nil
	}
	sess, err := a.chatMgr.GetSession(sessionID)
	if err != nil || sess == nil {
		return nil
	}
	return sess.Context
}

// ChatGetResourceSummary returns a summary of all connected resources for the welcome screen.
func (a *App) ChatGetResourceSummary() map[string]interface{} {
	if a.chatOrch == nil {
		return map[string]interface{}{}
	}
	return a.chatOrch.GetResourceSummary()
}

// ChatGetTokenUsage returns cumulative token usage for a session.
func (a *App) ChatGetTokenUsage(sessionID string) map[string]interface{} {
	if a.chatMgr == nil {
		return map[string]interface{}{}
	}
	sess, err := a.chatMgr.GetSession(sessionID)
	if err != nil {
		return map[string]interface{}{}
	}
	return map[string]interface{}{
		"total_tokens":  sess.TokenUsage.TotalTokens,
		"message_count": sess.TokenUsage.MessageCount,
	}
}

// ChatCancelSend cancels the currently running chat send, if any.
func (a *App) ChatCancelSend() {
	a.chatCancelMu.Lock()
	fn := a.chatCancelFn
	a.chatCancelMu.Unlock()
	if fn != nil {
		fn()
	}
}

// ChatInvalidateCache forces the orchestrator to reload discovery context.
func (a *App) ChatInvalidateCache() {
	if a.chatOrch != nil {
		a.chatOrch.InvalidateCache()
	}
}

// ChatRoutePrompt detects the intent of a user prompt (text/image/video/audio)
// and returns the available models for that intent. Called from the frontend
// on input change (debounced) to show appropriate model options.
func (a *App) ChatRoutePrompt(prompt, providerName string) map[string]interface{} {
	if a.cfg == nil {
		return map[string]interface{}{
			"intent": "text", "confidence": 1.0, "models": []interface{}{}, "available": false,
		}
	}

	// Build profileModels map from cached profile model lists (populated by LLMTestProfile calls)
	profileModels := a.buildProfileModelMap(providerName)

	result := chat.RoutePrompt(prompt, a.cfg, profileModels)

	// Convert models to generic map slice for Wails JSON
	modelsOut := make([]map[string]interface{}, 0, len(result.Models))
	for _, m := range result.Models {
		caps := make([]string, len(m.Capabilities))
		for i, c := range m.Capabilities {
			caps[i] = string(c)
		}
		modelsOut = append(modelsOut, map[string]interface{}{
			"id":           m.ID,
			"name":         m.Name,
			"provider":     m.Provider,
			"capabilities": caps,
		})
	}

	return map[string]interface{}{
		"intent":     string(result.Intent),
		"confidence": result.Confidence,
		"models":     modelsOut,
		"available":  result.Available,
		"defaults":   result.Defaults,
	}
}

// ChatSendUnified sends a message through the unified router. When the detected
// intent is image/video/audio, it automatically calls the appropriate media
// generation function and stores the result as a chat message in the session.
func (a *App) ChatSendUnified(
	sessionID, message, mode, model, providerName string,
	attachments []chat.Attachment,
	intentOverride string,
	mediaOpts map[string]interface{},
) ([]chat.Message, error) {
	// Determine intent
	intent := chat.PromptIntent(intentOverride)
	if intent == "" || intent == "text" {
		// No media intent — delegate to standard text chat flow
		return a.ChatSendMessage(sessionID, message, mode, model, providerName, attachments)
	}

	// Media intent — ensure we have a session
	if a.chatMgr == nil {
		return nil, fmt.Errorf("chat system not initialized")
	}

	// Auto-create session if needed
	if sessionID == "" {
		sess := a.chatMgr.CreateSession([]chat.Skill{chat.SkillGeneral})
		if sess == nil {
			return nil, fmt.Errorf("failed to create session")
		}
		sessionID = sess.ID
	}

	// Store user message
	userMsg := chat.Message{
		ID:          uuid.NewString(),
		Role:        "user",
		Content:     message,
		Mode:        chat.Mode(mode),
		Attachments: attachments,
		Timestamp:   time.Now(),
		Metadata:    map[string]interface{}{"intent": string(intent)},
	}
	if err := a.chatMgr.AppendMessage(sessionID, userMsg); err != nil {
		return nil, err
	}

	// Auto-title if first message
	sess, _ := a.chatMgr.GetSession(sessionID)
	if sess != nil && sess.Title == "New Chat" && len(sess.Messages) == 1 {
		title := message
		if len(title) > 60 {
			title = title[:60] + "…"
		}
		_ = a.chatMgr.RenameSession(sessionID, title)
	}

	// Inject profile_name into opts
	if mediaOpts == nil {
		mediaOpts = make(map[string]interface{})
	}
	if providerName != "" {
		mediaOpts["profile_name"] = providerName
	}
	if model != "" {
		mediaOpts["model"] = model
	}

	var assistantContent string
	var mediaType string

	switch intent {
	case chat.IntentImage:
		mediaType = "image"
		result, err := a.MediaGenerateImage(message, mediaOpts)
		if err != nil {
			return nil, fmt.Errorf("image generation failed: %w", err)
		}
		assistantContent = buildMediaContent("image", message, result)

	case chat.IntentVideo:
		mediaType = "video"
		result, err := a.MediaGenerateVideo(message, mediaOpts)
		if err != nil {
			return nil, fmt.Errorf("video generation failed: %w", err)
		}
		assistantContent = buildMediaContent("video", message, result)

	case chat.IntentAudio:
		mediaType = "audio"
		result, err := a.MediaGenerateAudio(message, mediaOpts)
		if err != nil {
			return nil, fmt.Errorf("audio generation failed: %w", err)
		}
		assistantContent = buildMediaContent("audio", message, result)

	case chat.IntentDocx:
		mediaType = "docx"
		result, err := a.chatGenerateDocument(message, "docx", model, providerName)
		if err != nil {
			return nil, fmt.Errorf("Word document generation failed: %w", err)
		}
		assistantContent = result

	case chat.IntentPptx:
		mediaType = "pptx"
		result, err := a.chatGenerateDocument(message, "pptx", model, providerName)
		if err != nil {
			return nil, fmt.Errorf("PowerPoint generation failed: %w", err)
		}
		assistantContent = result

	default:
		return a.ChatSendMessage(sessionID, message, mode, model, providerName, attachments)
	}

	// Store assistant message with media content
	assistantMsg := chat.Message{
		ID:        uuid.NewString(),
		Role:      "assistant",
		Content:   assistantContent,
		Timestamp: time.Now(),
		Metadata:  map[string]interface{}{"media_type": mediaType, "intent": string(intent)},
	}
	if err := a.chatMgr.AppendMessage(sessionID, assistantMsg); err != nil {
		return nil, err
	}

	return []chat.Message{assistantMsg}, nil
}

// chatGenerateDocument uses the LLM to compose structured sections from the user's
// prompt, then generates a .docx or .pptx file and opens a save dialog.
func (a *App) chatGenerateDocument(prompt, format, model, providerName string) (string, error) {
	// Build the LLM client (use profile if specified)
	llmClient := a.llmClient
	if providerName != "" {
		if pc := a.getProfileClient(providerName); pc != nil {
			llmClient = pc
		}
	}
	if llmClient == nil || !llmClient.Available() {
		return "", fmt.Errorf("LLM not configured — set up a provider in Settings → LLM")
	}

	// Choose system prompt based on format
	var systemPrompt string
	if format == "pptx" {
		systemPrompt = `You are a presentation generator. Given the user's request, produce a JSON array of slides.
Each slide is an object with these fields:
  "title": string (slide title)
  "bullets": array of strings (bullet points, optional)
  "body": string (paragraph text, optional — used if no bullets)
  "bodyRight": string (right column for two-column slides, optional)
  "notes": string (speaker notes, optional)
  "layout": string (one of: "title", "content", "section", "twocol", "blank" — default: "content")
Output ONLY a raw JSON array — no markdown fences, no explanation.
Make slides professional, well-structured, 6-15 slides typically.`
	} else {
		systemPrompt = `You are a document generator. Given the user's request, produce a JSON object with:
  "title": string (document title)
  "sections": array of section objects
Each section has:
  "title": string (section heading)
  "content": string (paragraph text, supports newlines)
  "level": number (1-4 for heading level, default 2)
  "table": optional {"headers": ["col1","col2"], "rows": [["a","b"],["c","d"]]}
  "subsections": optional array of nested section objects
Output ONLY a raw JSON object — no markdown fences, no explanation.
Make the document professional, well-structured, and comprehensive.`
	}

	userPrompt := prompt
	if model != "" {
		llmClient.SetModel(model)
	}

	resp, err := llmClient.Complete(a.ctx, systemPrompt, userPrompt)
	if err != nil {
		return "", fmt.Errorf("LLM call failed: %w", err)
	}

	raw := strings.TrimSpace(resp.Content)
	// Strip markdown code fences if the LLM wrapped the output
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var fileBytes []byte
	var ext, mimeType, icon string

	if format == "pptx" {
		var slides []docgen.SlideContent
		if err := json.Unmarshal([]byte(raw), &slides); err != nil {
			return "", fmt.Errorf("failed to parse LLM slide output: %w", err)
		}
		style := docgen.DefaultPptxStyle()
		fileBytes, err = docgen.GeneratePptxFromSlides(slides, style)
		if err != nil {
			return "", fmt.Errorf("PPTX generation failed: %w", err)
		}
		ext = "pptx"
		mimeType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		icon = "📊 PowerPoint"
	} else {
		var doc struct {
			Title    string                   `json:"title"`
			Sections []docgen.DocumentSection `json:"sections"`
		}
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return "", fmt.Errorf("failed to parse LLM document output: %w", err)
		}
		style := docgen.DefaultStyle()
		fileBytes, err = docgen.GenerateFromSections(doc.Title, doc.Sections, style)
		if err != nil {
			return "", fmt.Errorf("DOCX generation failed: %w", err)
		}
		ext = "docx"
		mimeType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		icon = "📝 Word Document"
	}

	// Offer save dialog
	defaultFilename := "generated." + ext
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save " + strings.ToUpper(ext) + " Document",
		DefaultFilename: defaultFilename,
		Filters: []runtime.FileFilter{
			{DisplayName: strings.ToUpper(ext) + " Files", Pattern: "*." + ext},
		},
	})
	if err != nil {
		return "", fmt.Errorf("save dialog error: %w", err)
	}
	if path == "" {
		return fmt.Sprintf("**%s generated** for: _%s_\n\n_Document was generated but save was cancelled._", icon, prompt), nil
	}

	if err := os.WriteFile(path, fileBytes, 0600); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	_ = mimeType
	content := fmt.Sprintf("**%s generated** for: _%s_\n\n", icon, prompt)
	content += fmt.Sprintf("📁 Saved to: `%s` (%d KB)\n", path, len(fileBytes)/1024)
	return content, nil
}

// ChatGenerateDocx generates a Word document from a prompt.
// Exposed to frontend as a Wails binding.
func (a *App) ChatGenerateDocx(prompt, model, providerName string) (string, error) {
	return a.chatGenerateDocument(prompt, "docx", model, providerName)
}

// ChatGeneratePptx generates a PowerPoint presentation from a prompt.
// Exposed to frontend as a Wails binding.
func (a *App) ChatGeneratePptx(prompt, model, providerName string) (string, error) {
	return a.chatGenerateDocument(prompt, "pptx", model, providerName)
}

// buildMediaContent creates the markdown + MEDIA tag content for a media result.
func buildMediaContent(mediaType, prompt string, result map[string]interface{}) string {
	var icon string
	switch mediaType {
	case "image":
		icon = "🎨 Image"
	case "video":
		icon = "🎬 Video"
	case "audio":
		icon = "🎵 Audio"
	}
	content := fmt.Sprintf("**%s generated** for: _%s_\n\n", icon, prompt)

	switch mediaType {
	case "image":
		if images, ok := result["images"].([]map[string]interface{}); ok && len(images) > 0 {
			img := images[0]
			if b64, ok := img["b64_json"].(string); ok && b64 != "" {
				mime, _ := img["mime_type"].(string)
				if mime == "" {
					mime = "image/png"
				}
				content += fmt.Sprintf("[MEDIA:image|data:%s;base64,%s]", mime, b64)
			} else if url, ok := img["url"].(string); ok {
				content += fmt.Sprintf("[MEDIA:image|%s]", url)
			}
		}
		if rp, ok := result["revised_prompt"].(string); ok && rp != "" {
			content += fmt.Sprintf("\n\n_Revised prompt: %s_", rp)
		}
	case "video":
		if url, ok := result["url"].(string); ok && url != "" {
			content += fmt.Sprintf("[MEDIA:video|%s]", url)
		} else if b64, ok := result["b64"].(string); ok && b64 != "" {
			content += "[MEDIA:video|data:video/mp4;base64," + b64 + "]"
		} else if status, ok := result["status"].(string); ok && status == "pending" {
			jobID, _ := result["job_id"].(string)
			content += fmt.Sprintf("_Video is being processed (job: %s). It will appear when ready._", jobID)
		}
	case "audio":
		if b64, ok := result["audio_base64"].(string); ok && b64 != "" {
			mime, _ := result["mime_type"].(string)
			if mime == "" {
				mime = "audio/mpeg"
			}
			content += fmt.Sprintf("[MEDIA:audio|data:%s;base64,%s]", mime, b64)
		}
	}

	return content
}

// buildProfileModelMap constructs the profile model map that the router needs.
// When providerName is specified, it returns models only for that provider.
func (a *App) buildProfileModelMap(providerName string) map[string][]chat.ModelInfo {
	result := make(map[string][]chat.ModelInfo)
	if a.cfg == nil {
		return result
	}

	// If a specific provider is selected, just return models from its profile
	if providerName != "" {
		for _, p := range a.cfg.LLMProfiles {
			if p.Name == providerName {
				// Use the profile's configured model as a seed
				if p.Model != "" {
					result[providerName] = []chat.ModelInfo{{
						ID:       p.Model,
						Name:     p.Model,
						Provider: providerName,
					}}
				}
				break
			}
		}
		return result
	}

	// Return the default LLM model
	if a.cfg.LLM.Model != "" {
		result["default"] = []chat.ModelInfo{{
			ID:       a.cfg.LLM.Model,
			Name:     a.cfg.LLM.Model,
			Provider: a.cfg.LLM.Provider,
		}}
	}
	return result
}

// ChatPickAttachment opens a native file picker and returns attachment metadata.
func (a *App) ChatPickAttachment() (*chat.Attachment, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Attach File",
		Filters: []runtime.FileFilter{
			{DisplayName: "Images", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.svg;*.bmp"},
			{DisplayName: "Documents", Pattern: "*.txt;*.md;*.json;*.yaml;*.yml;*.xml;*.csv;*.log;*.sql;*.pdf;*.docx;*.doc"},
			{DisplayName: "All Files", Pattern: "*"},
		},
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancelled
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read file: %w", err)
	}

	mime := "application/octet-stream"
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png":
		mime = "image/png"
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".gif":
		mime = "image/gif"
	case ".webp":
		mime = "image/webp"
	case ".svg":
		mime = "image/svg+xml"
	case ".bmp":
		mime = "image/bmp"
	case ".txt", ".log":
		mime = "text/plain"
	case ".md":
		mime = "text/markdown"
	case ".json":
		mime = "application/json"
	case ".yaml", ".yml":
		mime = "text/yaml"
	case ".xml":
		mime = "text/xml"
	case ".csv":
		mime = "text/csv"
	case ".sql":
		mime = "text/x-sql"
	case ".pdf":
		mime = "application/pdf"
	case ".docx":
		mime = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".doc":
		mime = "application/msword"
	}

	return &chat.Attachment{
		ID:       uuid.NewString(),
		Name:     filepath.Base(path),
		Path:     path,
		MimeType: mime,
		Size:     info.Size(),
	}, nil
}

// ChatReadAttachment returns the base64-encoded content of an attachment for preview.
func (a *App) ChatReadAttachment(path string) (string, error) {
	// Security: only allow reading files that exist and are < 10MB
	clean := filepath.Clean(path)
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("file not found: %w", err)
	}
	if info.Size() > 10*1024*1024 {
		return "", fmt.Errorf("file too large (max 10MB)")
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// ChatSaveFileBlob decodes a base64-encoded file blob, saves it to a temp directory,
// and returns attachment metadata. Used for clipboard paste and drag-and-drop.
func (a *App) ChatSaveFileBlob(base64Data, fileName, mimeType string) (*chat.Attachment, error) {
	if base64Data == "" {
		return nil, fmt.Errorf("empty data")
	}
	if len(base64Data) > 20*1024*1024 { // ~15 MB decoded limit
		return nil, fmt.Errorf("file too large (max 15MB)")
	}
	data, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		return nil, fmt.Errorf("invalid base64: %w", err)
	}

	// Sanitize file name
	name := filepath.Base(fileName)
	if name == "" || name == "." {
		name = "pasted" + extensionForMIME(mimeType)
	}

	tmpDir := filepath.Join(os.TempDir(), "squadlogic-attachments")
	if err := os.MkdirAll(tmpDir, 0700); err != nil {
		return nil, fmt.Errorf("temp dir: %w", err)
	}

	// Use a UUID prefix to avoid collisions
	tmpFile := filepath.Join(tmpDir, fmt.Sprintf("%s-%s", uuid.NewString(), name))
	if err := os.WriteFile(tmpFile, data, 0600); err != nil {
		return nil, fmt.Errorf("write temp file: %w", err)
	}

	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return &chat.Attachment{
		ID:       uuid.NewString(),
		Name:     name,
		Path:     tmpFile,
		MimeType: mimeType,
		Size:     int64(len(data)),
	}, nil
}

// extensionForMIME returns a file extension for a common MIME type.
func extensionForMIME(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	default:
		return ".bin"
	}
}

// extractPDFText extracts plain text from a PDF file using ledongthuc/pdf.
func extractPDFText(filePath string) (string, error) {
	f, r, err := pdf.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	reader, err := r.GetPlainText()
	if err != nil {
		// Fallback: page-by-page extraction
		var sb strings.Builder
		for i := 1; i <= r.NumPage(); i++ {
			p := r.Page(i)
			if p.V.IsNull() {
				continue
			}
			text, e := p.GetPlainText(nil)
			if e == nil {
				sb.WriteString(text)
				sb.WriteByte('\n')
			}
		}
		return sb.String(), nil
	}
	text, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return string(text), nil
}

// extractDOCXText extracts plain text from a DOCX (Office Open XML) file.
// DOCX files are ZIP archives containing word/document.xml with text in <w:t> tags.
func extractDOCXText(filePath string) (string, error) {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return "", err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		defer rc.Close()

		data, err := io.ReadAll(rc)
		if err != nil {
			return "", err
		}

		// Extract text from <w:t> elements and add spaces between paragraphs
		var sb strings.Builder
		// Find all <w:t ...>text</w:t> occurrences
		wtRe := regexp.MustCompile(`<w:t(?:\s[^>]*)?>([^<]*)</w:t>`)
		parRe := regexp.MustCompile(`</w:p>`)

		// Replace paragraph endings with newlines first
		xmlStr := parRe.ReplaceAllString(string(data), "\n")
		matches := wtRe.FindAllStringSubmatch(xmlStr, -1)
		for _, m := range matches {
			sb.WriteString(m[1])
		}
		// Clean up excessive whitespace
		wsRe := regexp.MustCompile(`[ \t]+`)
		result := wsRe.ReplaceAllString(sb.String(), " ")
		return strings.TrimSpace(result), nil
	}
	return "", fmt.Errorf("word/document.xml not found in DOCX")
}

// ============================================================================
// Layer 3: Feature view data methods
// ============================================================================

// GetSprintBoard returns active sprint issues grouped by status columns.
func (a *App) GetSprintBoard(projectKey, assignee string, sprintID int) map[string]interface{} {
	result := map[string]interface{}{
		"columns":   []string{"To Do", "In Progress", "In Review", "Done"},
		"issues":    []interface{}{},
		"sprint":    "",
		"sprints":   []interface{}{},
		"assignees": []string{},
	}

	// Resolve Jira client
	jc := a.jiraClientForProject(projectKey)
	if jc == nil {
		return result
	}

	if projectKey == "" && a.cfg != nil {
		projectKey = a.cfg.Jira.ProjectKey
	}
	if projectKey == "" {
		return result
	}

	// Discover board + sprints for the project
	var availableSprints []map[string]interface{}
	boardID, boardErr := jc.GetBoardIDForProject(a.ctx, projectKey)
	if boardErr == nil {
		// Fetch active + closed + future sprints
		if sprints, err := jc.GetSprints(a.ctx, boardID, ""); err == nil {
			for _, s := range sprints {
				availableSprints = append(availableSprints, map[string]interface{}{
					"id":    s.ID,
					"name":  s.Name,
					"state": s.State,
				})
			}
		}
	}
	result["sprints"] = availableSprints

	var sr *jira.SearchResult
	var err error

	if sprintID > 0 {
		// Fetch issues for a specific sprint via Agile API
		sr, err = jc.GetSprintIssues(a.ctx, sprintID, 200)
		if err == nil {
			// Find sprint name
			for _, s := range availableSprints {
				if sid, _ := s["id"].(int); sid == sprintID {
					result["sprint"] = s["name"]
					break
				}
			}
		}
	} else {
		// Default: open sprints via JQL
		jql := fmt.Sprintf("project = %s AND sprint in openSprints()", projectKey)
		if assignee != "" {
			jql += fmt.Sprintf(" AND assignee = %q", assignee)
		}
		jql += " ORDER BY status ASC, priority DESC"
		sr, err = jc.SearchIssues(a.ctx, jql, 200)
	}

	if err != nil {
		// Fallback: recent issues
		jql := fmt.Sprintf("project = %s AND updated >= -14d", projectKey)
		if assignee != "" {
			jql += fmt.Sprintf(" AND assignee = %q", assignee)
		}
		jql += " ORDER BY status ASC, priority DESC"
		sr, err = jc.SearchIssues(a.ctx, jql, 200)
		if err != nil {
			return result
		}
		result["sprint"] = "Recent (last 14 days)"
	}

	// Apply assignee filter on results (needed for sprint-based fetch which doesn't support JQL)
	assigneeSet := map[string]bool{}
	var issues []map[string]interface{}
	for _, iss := range sr.Issues {
		if iss.Assignee != "" {
			assigneeSet[iss.Assignee] = true
		}
		if assignee != "" && iss.Assignee != assignee {
			continue
		}
		issues = append(issues, map[string]interface{}{
			"key":      iss.Key,
			"summary":  iss.Summary,
			"status":   iss.Status,
			"priority": iss.Priority,
			"assignee": iss.Assignee,
			"type":     iss.Type,
		})
	}
	var assignees []string
	for a := range assigneeSet {
		assignees = append(assignees, a)
	}
	sort.Strings(assignees)
	result["issues"] = issues
	result["assignees"] = assignees
	return result
}

// jiraClientForProject resolves a Jira client that owns the given projectKey.
// Falls back to the first available client.
func (a *App) jiraClientForProject(projectKey string) *jira.Client {
	if projectKey != "" && a.cfg != nil {
		for _, jCfg := range a.cfg.AllJiraConfigs() {
			if jCfg.ProjectKey == projectKey {
				if c, ok := a.jiraClients[jCfg.Name]; ok {
					return c
				}
			}
		}
	}
	return a.firstJiraClient()
}

// GetCICDPipelines returns paginated CI/CD workflow runs across all GitHub instances.
// Parameters: instance filter (empty=all), page (1-based), pageSize.
func (a *App) GetCICDPipelines(instanceFilter string, page, pageSize int) map[string]interface{} {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 25
	}

	var allRuns []map[string]interface{}
	for name, gc := range a.gitClients {
		if gc == nil || !gc.Available() {
			continue
		}
		if instanceFilter != "" && name != instanceFilter {
			continue
		}
		repo := ""
		if a.cfg != nil {
			for _, ghCfg := range a.cfg.AllGitHubConfigs() {
				if ghCfg.Name == name {
					repo = ghCfg.Repo
					break
				}
			}
		}
		if repo == "" {
			continue
		}

		runs, _, err := gc.ListAllWorkflowRuns(a.ctx, repo, 5)
		if err != nil {
			continue
		}
		for _, r := range runs {
			allRuns = append(allRuns, map[string]interface{}{
				"id":         r.ID,
				"name":       r.Name,
				"status":     r.Status,
				"conclusion": r.Conclusion,
				"branch":     r.Branch,
				"event":      r.Event,
				"url":        r.URL,
				"created_at": r.CreatedAt.Format(time.RFC3339),
				"updated_at": r.UpdatedAt.Format(time.RFC3339),
				"actor":      r.Actor,
				"repo":       repo,
				"instance":   name,
			})
		}
	}

	total := len(allRuns)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	// Compute summary stats from ALL runs (before pagination)
	successCount, failCount, runningCount := 0, 0, 0
	for _, r := range allRuns {
		if r["conclusion"] == "success" {
			successCount++
		} else if r["conclusion"] == "failure" {
			failCount++
		}
		if r["status"] == "in_progress" {
			runningCount++
		}
	}

	return map[string]interface{}{
		"items":     allRuns[start:end],
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"stats": map[string]interface{}{
			"success": successCount,
			"failed":  failCount,
			"running": runningCount,
		},
	}
}

// GetTestCasesSummary returns test cases from investigations and discovery.
func (a *App) GetTestCasesSummary() map[string]interface{} {
	result := map[string]interface{}{
		"total":       0,
		"passed":      0,
		"failed":      0,
		"skipped":     0,
		"test_suites": []interface{}{},
	}

	// Gather from workflow run history
	if a.workflowRunner != nil {
		runs := a.workflowRunner.ListRuns()
		passed, failed, total := 0, 0, 0
		var suites []map[string]interface{}
		for _, run := range runs {
			suite := map[string]interface{}{
				"name":       run.WorkflowName,
				"run_id":     run.ID,
				"status":     string(run.Status),
				"steps":      len(run.StepResults),
				"started_at": run.StartedAt.Format(time.RFC3339),
				"duration":   run.DurationMs,
			}
			stepPassed, stepFailed := 0, 0
			for _, sr := range run.StepResults {
				total++
				if sr.Status == "success" {
					passed++
					stepPassed++
				} else if sr.Status == "failed" {
					failed++
					stepFailed++
				}
			}
			suite["passed"] = stepPassed
			suite["failed"] = stepFailed
			suites = append(suites, suite)
		}
		result["total"] = total
		result["passed"] = passed
		result["failed"] = failed
		result["skipped"] = total - passed - failed
		result["test_suites"] = suites
	}

	return result
}

// ── Test Suite Management ──────────────────────────────────────────────────────

// ListTestSuites returns all saved test suites.
func (a *App) ListTestSuites() []map[string]interface{} {
	if a.dataStore == nil {
		return nil
	}
	ids, err := a.dataStore.ListTestSuites()
	if err != nil {
		return nil
	}
	var suites []map[string]interface{}
	for _, id := range ids {
		var suite core.TestSuite
		if err := a.dataStore.LoadTestSuite(id, &suite); err != nil {
			continue
		}
		suites = append(suites, map[string]interface{}{
			"id":            suite.ID,
			"name":          suite.Name,
			"description":   suite.Description,
			"category":      suite.Category,
			"source":        suite.Source,
			"tags":          suite.Tags,
			"case_count":    len(suite.Cases),
			"base_url":      suite.BaseURL,
			"status":        suite.Status,
			"k8s_cluster":   suite.K8sCluster,
			"k8s_namespace": suite.K8sNamespace,
			"k8s_pod":       suite.K8sPod,
			"created_at":    suite.CreatedAt,
			"updated_at":    suite.UpdatedAt,
		})
	}
	return suites
}

// GetTestSuite returns a single test suite with all cases.
func (a *App) GetTestSuite(suiteID string) map[string]interface{} {
	if a.dataStore == nil {
		return nil
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return nil
	}
	cases := make([]map[string]interface{}, len(suite.Cases))
	for i, c := range suite.Cases {
		steps := make([]map[string]interface{}, len(c.Steps))
		for j, s := range c.Steps {
			stepMap := map[string]interface{}{
				"order":      s.Order,
				"action":     s.Action,
				"expected":   s.Expected,
				"agent_name": s.AgentName,
				"status":     s.Status,
			}
			if s.Method != "" {
				stepMap["method"] = s.Method
			}
			if s.URL != "" {
				stepMap["url"] = s.URL
			}
			if len(s.Headers) > 0 {
				stepMap["headers"] = s.Headers
			}
			if s.Payload != nil {
				stepMap["payload"] = s.Payload
			}
			if len(s.QueryParams) > 0 {
				stepMap["query_params"] = s.QueryParams
			}
			steps[j] = stepMap
		}
		caseMap := map[string]interface{}{
			"id":       c.ID,
			"title":    c.Title,
			"category": c.Category,
			"tags":     c.Tags,
			"status":   c.Status,
			"steps":    steps,
		}
		if len(c.Parameters) > 0 {
			caseMap["parameters"] = c.Parameters
		}
		if c.RequestBody != nil {
			caseMap["request_body"] = c.RequestBody
		}
		cases[i] = caseMap
	}
	return map[string]interface{}{
		"id":            suite.ID,
		"name":          suite.Name,
		"description":   suite.Description,
		"category":      suite.Category,
		"source":        suite.Source,
		"tags":          suite.Tags,
		"cases":         cases,
		"auth":          suite.Auth,
		"base_url":      suite.BaseURL,
		"spec_url":      suite.SpecURL,
		"k8s_cluster":   suite.K8sCluster,
		"k8s_namespace": suite.K8sNamespace,
		"k8s_pod":       suite.K8sPod,
		"status":        suite.Status,
		"created_at":    suite.CreatedAt,
		"updated_at":    suite.UpdatedAt,
	}
}

// SaveTestSuite creates or updates a test suite.
func (a *App) SaveTestSuite(suiteJSON string) (map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := json.Unmarshal([]byte(suiteJSON), &suite); err != nil {
		return nil, fmt.Errorf("invalid suite JSON: %w", err)
	}
	if suite.ID == "" {
		suite.ID = uuid.New().String()
		suite.CreatedAt = time.Now().Format(time.RFC3339)
	}
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	if suite.Status == "" {
		suite.Status = "draft"
	}
	if err := a.dataStore.SaveTestSuite(suite.ID, &suite); err != nil {
		return nil, err
	}
	return map[string]interface{}{"id": suite.ID, "name": suite.Name}, nil
}

// DeleteTestSuite removes a test suite.
func (a *App) DeleteTestSuite(suiteID string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	return a.dataStore.DeleteTestSuite(suiteID)
}

// GenerateLifecycleSuites discovers API spec and generates CRUD lifecycle test suites.
func (a *App) GenerateLifecycleSuites(specURL, specJSON string) (map[string]interface{}, error) {
	agent := a.findAgent("APIDiscovery")
	if agent == nil {
		return nil, fmt.Errorf("APIDiscovery agent not available")
	}

	// Step 1: Discover endpoints
	discoverJob := &core.Job{
		ID:        uuid.New().String(),
		AgentName: "APIDiscovery",
		TaskType:  "api_discover",
		Params: map[string]interface{}{
			"action":    "discover",
			"spec_url":  specURL,
			"spec_json": specJSON,
		},
	}
	discoverResult, err := agent.Execute(a.ctx, discoverJob)
	if err != nil || discoverResult.Status != core.AgentStatusSuccess {
		errMsg := "failed to discover endpoints"
		if err != nil {
			errMsg = err.Error()
		} else if discoverResult.Error != "" {
			errMsg = discoverResult.Error
		}
		return nil, fmt.Errorf(errMsg)
	}

	endpoints := discoverResult.Data["endpoints"]
	baseURL, _ := discoverResult.Data["base_url"].(string)
	title, _ := discoverResult.Data["title"].(string)
	securitySchemes := discoverResult.Data["security_schemes"]

	// Step 2: Generate lifecycle suites from endpoints
	genJob := &core.Job{
		ID:        uuid.New().String(),
		AgentName: "APIDiscovery",
		TaskType:  "api_discover",
		Params: map[string]interface{}{
			"action":           "generate_lifecycle_suites",
			"endpoints":        endpoints,
			"base_url":         baseURL,
			"spec_url":         specURL,
			"security_schemes": securitySchemes,
		},
	}

	// Convert endpoints to []interface{} for the agent
	if endpointSlice, ok := endpoints.([]core.DiscoveredEndpoint); ok {
		iface := make([]interface{}, len(endpointSlice))
		for i, e := range endpointSlice {
			b, _ := json.Marshal(e)
			var m map[string]interface{}
			json.Unmarshal(b, &m)
			iface[i] = m
		}
		genJob.Params["endpoints"] = iface
	}

	genResult, err := agent.Execute(a.ctx, genJob)
	if err != nil || genResult.Status != core.AgentStatusSuccess {
		errMsg := "failed to generate lifecycle suites"
		if err != nil {
			errMsg = err.Error()
		} else if genResult != nil && genResult.Error != "" {
			errMsg = genResult.Error
		}
		return nil, fmt.Errorf(errMsg)
	}

	// Step 3: Save generated suites to store
	suites, _ := genResult.Data["suites"].([]core.TestSuite)
	savedCount := 0
	var savedIDs []string
	for _, suite := range suites {
		if a.dataStore != nil {
			if err := a.dataStore.SaveTestSuite(suite.ID, &suite); err == nil {
				savedCount++
				savedIDs = append(savedIDs, suite.ID)
			}
		}
	}

	return map[string]interface{}{
		"api_title":      title,
		"base_url":       baseURL,
		"endpoint_count": discoverResult.Data["endpoint_count"],
		"suite_count":    len(suites),
		"saved_count":    savedCount,
		"suite_ids":      savedIDs,
	}, nil
}

// CreateTestSuiteJob converts a test suite into a workflow job for execution via the agentic workflow engine.
func (a *App) CreateTestSuiteJob(suiteID, environment string) (map[string]interface{}, error) {
	if a.dataStore == nil || a.workflowRunner == nil {
		return nil, fmt.Errorf("data store or workflow runner not initialized")
	}

	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return nil, fmt.Errorf("suite not found: %w", err)
	}

	// Build workflow steps from test cases
	var steps []workflow.Step
	for i, tc := range suite.Cases {
		if len(tc.Steps) == 0 {
			continue
		}
		step := tc.Steps[0] // primary step
		params := map[string]interface{}{
			"url":    suite.BaseURL,
			"action": step.Action,
		}
		taskType := "http_test"
		agentName := step.AgentName
		if agentName == "" {
			agentName = "APIProbe"
		}

		// Set condition: first step always runs, subsequent require previous success
		cond := workflow.CondPrevSuccess
		if i == 0 {
			cond = workflow.CondAlways
		}

		steps = append(steps, workflow.Step{
			ID:        fmt.Sprintf("step_%d", i+1),
			Name:      tc.Title,
			Agent:     agentName,
			TaskType:  taskType,
			Params:    params,
			Condition: cond,
			OnFailure: "stop",
		})
	}

	if len(steps) == 0 {
		return nil, fmt.Errorf("suite has no executable test cases")
	}

	// Add K8s log capture step at the end if configured
	if suite.K8sCluster != "" && suite.K8sPod != "" {
		ns := suite.K8sNamespace
		if ns == "" {
			ns = "default"
		}
		steps = append(steps, workflow.Step{
			ID:       "step_k8s_logs",
			Name:     "Capture K8s Pod Logs",
			Agent:    "OpsGuard",
			TaskType: "k8s_logs",
			Params: map[string]interface{}{
				"cluster":   suite.K8sCluster,
				"pod":       suite.K8sPod,
				"namespace": ns,
				"tail":      200,
			},
			Condition: workflow.CondAlways, // always capture logs
		})
	}

	// Create workflow definition
	wfDef := workflow.Definition{
		ID:          "testsuite-" + suite.ID[:8],
		Name:        "Test Suite: " + suite.Name,
		Description: suite.Description,
		Category:    "e2e",
		Steps:       steps,
	}

	// Save as a custom workflow
	wfJSON, _ := json.Marshal(wfDef)
	if _, err := a.workflowRunner.SaveWorkflow(wfJSON); err != nil {
		return nil, fmt.Errorf("failed to save workflow: %w", err)
	}

	// Create a job from the workflow
	if environment == "" {
		environment = "default"
	}
	job := &workflow.Job{
		Name:         "Job: " + suite.Name,
		WorkflowID:   wfDef.ID,
		WorkflowName: wfDef.Name,
		Environment:  environment,
		Params: map[string]interface{}{
			"suite_id":   suiteID,
			"suite_name": suite.Name,
			"base_url":   suite.BaseURL,
		},
	}
	if err := a.workflowRunner.SaveJob(job); err != nil {
		return nil, fmt.Errorf("failed to save job: %w", err)
	}

	return map[string]interface{}{
		"job_id":      job.ID,
		"job_name":    job.Name,
		"workflow_id": wfDef.ID,
		"step_count":  len(steps),
	}, nil
}

// RunTestSuite executes a test suite directly and captures K8s pod logs if configured.
func (a *App) RunTestSuite(suiteID string) (map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}

	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return nil, fmt.Errorf("suite not found: %w", err)
	}

	startTime := time.Now()
	run := core.TestSuiteRun{
		ID:        uuid.New().String(),
		SuiteID:   suite.ID,
		SuiteName: suite.Name,
		Status:    "running",
		StartedAt: startTime.Format(time.RFC3339),
	}

	// Acquire auth tokens — supports multi-user profiles
	// Build a map of user-name → Authorization header value
	userTokens := map[string]string{}
	if suite.Auth != nil && len(suite.Auth.Users) > 0 {
		for _, u := range suite.Auth.Users {
			hdr, err := a.resolveAuthUserToken(&u)
			if err != nil {
				return nil, fmt.Errorf("token acquisition failed for user %q: %w", u.Name, err)
			}
			if hdr != "" {
				userTokens[u.Name] = hdr
			}
		}
		// Inject per-case tokens based on AuthUserRef (or DefaultUser)
		for ci := range suite.Cases {
			userName := suite.Cases[ci].AuthUserRef
			if userName == "" {
				userName = suite.Auth.DefaultUser
			}
			if userName == "" {
				continue
			}
			if tok, ok := userTokens[userName]; ok {
				for si := range suite.Cases[ci].Steps {
					if suite.Cases[ci].Steps[si].Headers == nil {
						suite.Cases[ci].Steps[si].Headers = map[string]string{}
					}
					suite.Cases[ci].Steps[si].Headers["Authorization"] = tok
				}
			}
		}
	} else if suite.Auth != nil && suite.Auth.Strategy == "oidc" {
		// Legacy single-user OIDC path (no Users configured)
		if a.authMiddleware == nil {
			return nil, fmt.Errorf("OIDC auth requested but no auth middleware configured")
		}
		provider := suite.Auth.Provider
		scope := suite.Auth.Scopes
		if scope == "" {
			scope = "openid"
		}
		req, _ := http.NewRequest("GET", "https://placeholder", nil)
		cfg := &security.AuthRequestConfig{
			Method:   security.AuthMethodOIDC,
			Provider: provider,
			Scope:    scope,
		}
		if err := a.authMiddleware.Apply(req, cfg); err != nil {
			return nil, fmt.Errorf("OIDC token acquisition failed: %w", err)
		}
		oidcAuthHeader := req.Header.Get("Authorization")
		if oidcAuthHeader == "" {
			return nil, fmt.Errorf("OIDC provider returned no token")
		}
		for ci := range suite.Cases {
			for si := range suite.Cases[ci].Steps {
				if suite.Cases[ci].Steps[si].Headers == nil {
					suite.Cases[ci].Steps[si].Headers = map[string]string{}
				}
				suite.Cases[ci].Steps[si].Headers["Authorization"] = oidcAuthHeader
			}
		}
	}

	// Execute each test case as an agent job (with per-case timeout to prevent hanging)
	allPassed := true
	totalCases := len(suite.Cases)
	for i, tc := range suite.Cases {
		caseStart := time.Now()

		// Emit progress event for real-time UI updates
		runtime.EventsEmit(a.ctx, "testsuite:progress", map[string]interface{}{
			"suite_id":   suite.ID,
			"current":    i + 1,
			"total":      totalCases,
			"case_title": tc.Title,
			"status":     "running",
		})

		if len(tc.Steps) == 0 {
			run.CaseResults = append(run.CaseResults, core.TestCaseResult{
				CaseID: tc.ID, CaseTitle: tc.Title, Status: "skipped",
			})
			continue
		}

		step := tc.Steps[0]
		agentName := step.AgentName
		if agentName == "" {
			agentName = "APIProbe"
		}

		agent := a.findAgent(agentName)
		if agent == nil {
			run.CaseResults = append(run.CaseResults, core.TestCaseResult{
				CaseID: tc.ID, CaseTitle: tc.Title, Status: "failed",
				Error:      fmt.Sprintf("agent %s not available", agentName),
				DurationMs: time.Since(caseStart).Milliseconds(),
			})
			allPassed = false
			continue
		}

		job := &core.Job{
			ID:        uuid.New().String(),
			AgentName: agentName,
			TaskType:  "http_test",
			Params: map[string]interface{}{
				"url":      suite.BaseURL,
				"action":   step.Action,
				"expected": step.Expected,
			},
		}

		// Per-case timeout to prevent the suite from getting stuck
		caseCtx, caseCancel := context.WithTimeout(a.ctx, 15*time.Second)
		result, err := agent.Execute(caseCtx, job)
		caseCancel()

		status := "passed"
		errMsg := ""
		if err != nil {
			status = "failed"
			if caseCtx.Err() == context.DeadlineExceeded {
				errMsg = "timed out after 15s"
			} else {
				errMsg = err.Error()
			}
			allPassed = false
		} else if result.Status == core.AgentStatusFailed {
			status = "failed"
			errMsg = result.Error
			allPassed = false
		}

		run.CaseResults = append(run.CaseResults, core.TestCaseResult{
			CaseID: tc.ID, CaseTitle: tc.Title, Status: status,
			Error: errMsg, DurationMs: time.Since(caseStart).Milliseconds(),
		})

		// Emit case completion progress
		runtime.EventsEmit(a.ctx, "testsuite:progress", map[string]interface{}{
			"suite_id":   suite.ID,
			"current":    i + 1,
			"total":      totalCases,
			"case_title": tc.Title,
			"status":     status,
		})
	}

	// Capture K8s pod logs if configured
	if suite.K8sCluster != "" && suite.K8sPod != "" {
		ns := suite.K8sNamespace
		if ns == "" {
			ns = "default"
		}
		runner := a.k8sRunners[suite.K8sCluster]
		if runner == nil && suite.K8sCluster == "primary" {
			runner = a.kubectlRunner
		}
		if runner != nil && runner.Available() {
			logs, err := runner.GetPodLogs(a.ctx, ns, suite.K8sPod, "", 200)
			if err == nil {
				run.PodLogs = logs
			}
		}
	}

	// Finalize
	run.CompletedAt = time.Now().Format(time.RFC3339)
	run.DurationMs = time.Since(startTime).Milliseconds()
	if allPassed {
		run.Status = "passed"
	} else {
		run.Status = "failed"
	}

	// Persist run
	a.dataStore.SaveTestSuiteRun(run.ID, &run)

	// Update suite status
	suite.Status = run.Status
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	a.dataStore.SaveTestSuite(suite.ID, &suite)

	// Build response
	caseResults := make([]map[string]interface{}, len(run.CaseResults))
	for i, cr := range run.CaseResults {
		caseResults[i] = map[string]interface{}{
			"case_id":     cr.CaseID,
			"case_title":  cr.CaseTitle,
			"status":      cr.Status,
			"error":       cr.Error,
			"duration_ms": cr.DurationMs,
		}
	}

	return map[string]interface{}{
		"run_id":       run.ID,
		"suite_name":   run.SuiteName,
		"status":       run.Status,
		"case_results": caseResults,
		"pod_logs":     run.PodLogs,
		"duration_ms":  run.DurationMs,
	}, nil
}

// --- Test Suite Run History ---

// ListTestSuiteRuns returns run history for a specific suite (or all suites if suiteID is empty).
func (a *App) ListTestSuiteRuns(suiteID string) ([]map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	ids, err := a.dataStore.ListTestSuiteRuns()
	if err != nil {
		return nil, err
	}
	var runs []map[string]interface{}
	for _, id := range ids {
		var run core.TestSuiteRun
		if err := a.dataStore.LoadJSON("test_suite_runs", id+".json", &run); err != nil {
			continue
		}
		if suiteID != "" && run.SuiteID != suiteID {
			continue
		}
		passed := 0
		failed := 0
		skipped := 0
		for _, cr := range run.CaseResults {
			switch cr.Status {
			case "passed":
				passed++
			case "failed":
				failed++
			case "skipped":
				skipped++
			}
		}
		runs = append(runs, map[string]interface{}{
			"id":           run.ID,
			"suite_id":     run.SuiteID,
			"suite_name":   run.SuiteName,
			"status":       run.Status,
			"started_at":   run.StartedAt,
			"completed_at": run.CompletedAt,
			"duration_ms":  run.DurationMs,
			"total_cases":  len(run.CaseResults),
			"passed":       passed,
			"failed":       failed,
			"skipped":      skipped,
		})
	}
	// Sort by started_at descending (most recent first)
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			if runs[j]["started_at"].(string) > runs[i]["started_at"].(string) {
				runs[i], runs[j] = runs[j], runs[i]
			}
		}
	}
	return runs, nil
}

// GetTestSuiteRun returns a single run with full case results.
func (a *App) GetTestSuiteRun(runID string) (map[string]interface{}, error) {
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}
	var run core.TestSuiteRun
	if err := a.dataStore.LoadJSON("test_suite_runs", runID+".json", &run); err != nil {
		return nil, fmt.Errorf("run not found: %w", err)
	}
	caseResults := make([]map[string]interface{}, len(run.CaseResults))
	for i, cr := range run.CaseResults {
		caseResults[i] = map[string]interface{}{
			"case_id":     cr.CaseID,
			"case_title":  cr.CaseTitle,
			"status":      cr.Status,
			"error":       cr.Error,
			"duration_ms": cr.DurationMs,
		}
	}
	return map[string]interface{}{
		"id":           run.ID,
		"suite_id":     run.SuiteID,
		"suite_name":   run.SuiteName,
		"status":       run.Status,
		"started_at":   run.StartedAt,
		"completed_at": run.CompletedAt,
		"duration_ms":  run.DurationMs,
		"case_results": caseResults,
		"pod_logs":     run.PodLogs,
	}, nil
}

// DeleteTestSuiteRun removes a run record.
func (a *App) DeleteTestSuiteRun(runID string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	return a.dataStore.DeleteFile("test_suite_runs", runID+".json")
}

// UpdateTestSuiteK8s updates the K8s log capture settings on a test suite.
func (a *App) UpdateTestSuiteK8s(suiteID, cluster, namespace, pod string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	suite.K8sCluster = cluster
	suite.K8sNamespace = namespace
	suite.K8sPod = pod
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// UpdateTestSuiteAuth updates the auth configuration for a test suite and injects
// the auth header into all test steps.
func (a *App) UpdateTestSuiteAuth(suiteID, strategy, token string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}

	// Update suite auth
	suite.Auth = &core.TestAuth{
		Strategy:       strategy,
		TokenInjection: "header",
	}

	// Determine auth header name and value
	authHeader := ""
	authValue := ""
	switch strategy {
	case "bearer":
		authHeader = "Authorization"
		authValue = "Bearer " + token
	case "basic":
		authHeader = "Authorization"
		authValue = "Basic " + token
	case "apikey":
		authHeader = "X-API-Key"
		authValue = token
	case "oidc":
		// OIDC tokens are acquired at runtime — don't inject a static header.
		// The provider/scopes are stored in TestAuth and resolved in RunTestSuite.
		suite.Auth.TokenInjection = "header"
		// Token field carries "provider|scopes" for OIDC
		if token != "" {
			parts := strings.SplitN(token, "|", 2)
			suite.Auth.Provider = parts[0]
			if len(parts) > 1 {
				suite.Auth.Scopes = parts[1]
			}
		}
	case "mfa_interactive":
		suite.Auth.TokenInjection = "mfa_session"
	case "none":
		suite.Auth = nil
	}

	// Inject static auth header into all test case steps (bearer/basic/apikey only)
	if authHeader != "" {
		for i := range suite.Cases {
			for j := range suite.Cases[i].Steps {
				if suite.Cases[i].Steps[j].Headers == nil {
					suite.Cases[i].Steps[j].Headers = map[string]string{}
				}
				suite.Cases[i].Steps[j].Headers[authHeader] = authValue
			}
		}
	} else if strategy == "none" {
		// Remove auth headers when strategy is "none"
		for i := range suite.Cases {
			for j := range suite.Cases[i].Steps {
				if suite.Cases[i].Steps[j].Headers != nil {
					delete(suite.Cases[i].Steps[j].Headers, "Authorization")
					delete(suite.Cases[i].Steps[j].Headers, "X-API-Key")
				}
			}
		}
	}
	// For "oidc" and "mfa_interactive", headers are injected at runtime by RunTestSuite

	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// --- Multi-User Auth Profile Management ---

// AddTestSuiteAuthUser adds a named auth user profile to the suite.
func (a *App) AddTestSuiteAuthUser(suiteID, name, strategy, provider, scopes, credentialRef, token, description string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	if name == "" {
		return fmt.Errorf("user name is required")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	if suite.Auth == nil {
		suite.Auth = &core.TestAuth{}
	}
	// Reject duplicates
	for _, u := range suite.Auth.Users {
		if u.Name == name {
			return fmt.Errorf("user %q already exists", name)
		}
	}
	suite.Auth.Users = append(suite.Auth.Users, core.AuthUser{
		Name:          name,
		Strategy:      strategy,
		Provider:      provider,
		Scopes:        scopes,
		CredentialRef: credentialRef,
		Token:         token,
		Description:   description,
	})
	// Auto-set default if this is the first user
	if suite.Auth.DefaultUser == "" {
		suite.Auth.DefaultUser = name
	}
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// UpdateTestSuiteAuthUser updates an existing named auth user profile.
func (a *App) UpdateTestSuiteAuthUser(suiteID, name, strategy, provider, scopes, credentialRef, token, description string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	if suite.Auth == nil {
		return fmt.Errorf("no auth configured")
	}
	for i, u := range suite.Auth.Users {
		if u.Name == name {
			suite.Auth.Users[i].Strategy = strategy
			suite.Auth.Users[i].Provider = provider
			suite.Auth.Users[i].Scopes = scopes
			suite.Auth.Users[i].CredentialRef = credentialRef
			suite.Auth.Users[i].Token = token
			suite.Auth.Users[i].Description = description
			suite.UpdatedAt = time.Now().Format(time.RFC3339)
			return a.dataStore.SaveTestSuite(suite.ID, &suite)
		}
	}
	return fmt.Errorf("user %q not found", name)
}

// RemoveTestSuiteAuthUser removes a named auth user profile from the suite.
func (a *App) RemoveTestSuiteAuthUser(suiteID, name string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	if suite.Auth == nil {
		return fmt.Errorf("no auth configured")
	}
	found := false
	filtered := suite.Auth.Users[:0]
	for _, u := range suite.Auth.Users {
		if u.Name == name {
			found = true
			continue
		}
		filtered = append(filtered, u)
	}
	if !found {
		return fmt.Errorf("user %q not found", name)
	}
	suite.Auth.Users = filtered
	// Reset default if the removed user was the default
	if suite.Auth.DefaultUser == name {
		if len(suite.Auth.Users) > 0 {
			suite.Auth.DefaultUser = suite.Auth.Users[0].Name
		} else {
			suite.Auth.DefaultUser = ""
		}
	}
	// Clear auth_user references from cases that pointed to the removed user
	for i := range suite.Cases {
		if suite.Cases[i].AuthUserRef == name {
			suite.Cases[i].AuthUserRef = ""
		}
	}
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// SetTestSuiteDefaultUser sets which auth user profile is used when cases don't specify one.
func (a *App) SetTestSuiteDefaultUser(suiteID, userName string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	if suite.Auth == nil || len(suite.Auth.Users) == 0 {
		return fmt.Errorf("no auth users configured")
	}
	found := false
	for _, u := range suite.Auth.Users {
		if u.Name == userName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("user %q not found in suite auth users", userName)
	}
	suite.Auth.DefaultUser = userName
	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// SetTestCaseAuthUser assigns a specific auth user profile to a test case.
func (a *App) SetTestCaseAuthUser(suiteID, caseID, userName string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	// Validate user name exists (empty means use default)
	if userName != "" && suite.Auth != nil {
		found := false
		for _, u := range suite.Auth.Users {
			if u.Name == userName {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("user %q not found in suite auth users", userName)
		}
	}
	for i := range suite.Cases {
		if suite.Cases[i].ID == caseID {
			suite.Cases[i].AuthUserRef = userName
			suite.UpdatedAt = time.Now().Format(time.RFC3339)
			return a.dataStore.SaveTestSuite(suite.ID, &suite)
		}
	}
	return fmt.Errorf("case %q not found in suite", caseID)
}

// UpdateTestStepDetails updates the headers, payload, and query params for a specific
// test step identified by suiteID, caseIndex, and stepIndex.
func (a *App) UpdateTestStepDetails(suiteID string, caseIdx, stepIdx int, headersJSON, payloadJSON, queryParamsJSON string) error {
	if a.dataStore == nil {
		return fmt.Errorf("data store not initialized")
	}
	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return fmt.Errorf("suite not found: %w", err)
	}
	if caseIdx < 0 || caseIdx >= len(suite.Cases) {
		return fmt.Errorf("case index %d out of range (0-%d)", caseIdx, len(suite.Cases)-1)
	}
	if stepIdx < 0 || stepIdx >= len(suite.Cases[caseIdx].Steps) {
		return fmt.Errorf("step index %d out of range (0-%d)", stepIdx, len(suite.Cases[caseIdx].Steps)-1)
	}
	step := &suite.Cases[caseIdx].Steps[stepIdx]

	// Update headers
	if headersJSON != "" {
		var headers map[string]string
		if err := json.Unmarshal([]byte(headersJSON), &headers); err != nil {
			return fmt.Errorf("invalid headers JSON: %w", err)
		}
		step.Headers = headers
	}

	// Update payload
	if payloadJSON != "" {
		var payload interface{}
		if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
			return fmt.Errorf("invalid payload JSON: %w", err)
		}
		step.Payload = payload
	}

	// Update query params
	if queryParamsJSON != "" {
		var qp map[string]string
		if err := json.Unmarshal([]byte(queryParamsJSON), &qp); err != nil {
			return fmt.Errorf("invalid query params JSON: %w", err)
		}
		step.QueryParams = qp
	}

	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	return a.dataStore.SaveTestSuite(suite.ID, &suite)
}

// GenerateTestData uses the LLM to generate realistic test data (headers, payload,
// query params) for every step in a test suite based on endpoint context.
func (a *App) GenerateTestData(suiteID, model, customPrompt string) (map[string]interface{}, error) {
	if a.llmClient == nil || !a.llmClient.Available() {
		return nil, fmt.Errorf("LLM not configured — set up an AI provider in Settings")
	}
	if a.dataStore == nil {
		return nil, fmt.Errorf("data store not initialized")
	}

	// Temporarily switch model if requested, restore after
	origModel := a.cfg.LLM.Model
	if model != "" {
		a.llmClient.SetModel(model)
	}
	defer func() { a.llmClient.SetModel(origModel) }()

	var suite core.TestSuite
	if err := a.dataStore.LoadTestSuite(suiteID, &suite); err != nil {
		return nil, fmt.Errorf("suite not found: %w", err)
	}

	// Build a compact description of every case+step for the LLM, including API spec metadata
	type stepDesc struct {
		CaseIdx     int                      `json:"case_idx"`
		StepIdx     int                      `json:"step_idx"`
		Method      string                   `json:"method"`
		URL         string                   `json:"url"`
		Action      string                   `json:"action"`
		Expected    string                   `json:"expected"`
		Parameters  []map[string]interface{} `json:"parameters,omitempty"`
		RequestBody interface{}              `json:"request_body,omitempty"`
	}
	var steps []stepDesc
	for ci, tc := range suite.Cases {
		for si, st := range tc.Steps {
			steps = append(steps, stepDesc{
				CaseIdx:     ci,
				StepIdx:     si,
				Method:      st.Method,
				URL:         st.URL,
				Action:      st.Action,
				Expected:    st.Expected,
				Parameters:  tc.Parameters,
				RequestBody: tc.RequestBody,
			})
		}
	}

	if len(steps) == 0 {
		return map[string]interface{}{"updated": 0}, nil
	}

	stepsJSON, _ := json.Marshal(steps)

	systemPrompt := `You are a QA test-data generator. Given a list of API/UI test steps with their OpenAPI parameter definitions and request body schemas, produce realistic test data for each step.

Rules:
- Use the "parameters" array to generate correct query_params (for "in":"query") and headers (for "in":"header"). Match parameter names, types, and use the example values when provided.
- Use the "request_body" schema to generate a payload whose shape and types match the schema definition. Fill all required fields.
- For HTTP methods POST/PUT/PATCH, generate a JSON payload matching the endpoint semantics and schema.
- For GET/DELETE, payload should be null.
- Generate appropriate HTTP headers (Content-Type, Accept, Authorization placeholder, etc.).
- Generate query parameters when parameters with "in":"query" exist, or when the URL/action implies them.
- Use realistic but fake values (names, emails, IDs). Never use real credentials.
- Keep payloads concise — typical request bodies, not huge datasets.
- For lifecycle suites (create → read → update → delete), ensure data consistency: use the same entity IDs and names across related steps so the full CRUD flow is coherent.
- For update/patch steps, only change a subset of fields from the create step — don't regenerate all fields.
- For delete steps, reference the same ID used in the create step.

Return ONLY a JSON array (no markdown fences) where each element matches:
{
  "case_idx": <int>,
  "step_idx": <int>,
  "headers": {"Header-Name": "value", ...},
  "payload": <object|null>,
  "query_params": {"key": "value", ...} or {}
}

Return one entry per input step, in the same order.`

	// Append user's custom instructions if provided
	if strings.TrimSpace(customPrompt) != "" {
		systemPrompt += "\n\nAdditional instructions from the user:\n" + strings.TrimSpace(customPrompt)
	}

	userPrompt := fmt.Sprintf("Suite: %s\nBase URL: %s\nCategory: %s\nSource: %s\nDescription: %s",
		suite.Name, suite.BaseURL, suite.Category, suite.Source, suite.Description)
	if suite.SpecURL != "" {
		userPrompt += fmt.Sprintf("\nOpenAPI Spec URL: %s", suite.SpecURL)
	}
	userPrompt += fmt.Sprintf("\n\nSteps (with parameter definitions and request body schemas):\n%s", string(stepsJSON))

	resp, err := a.llmClient.Complete(a.ctx, systemPrompt, userPrompt)
	if err != nil {
		return nil, fmt.Errorf("LLM error: %w", err)
	}

	// Clean up response — strip markdown fences if present
	raw := strings.TrimSpace(resp.Content)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var generated []struct {
		CaseIdx     int               `json:"case_idx"`
		StepIdx     int               `json:"step_idx"`
		Headers     map[string]string `json:"headers"`
		Payload     interface{}       `json:"payload"`
		QueryParams map[string]string `json:"query_params"`
	}
	if err := json.Unmarshal([]byte(raw), &generated); err != nil {
		return nil, fmt.Errorf("LLM returned invalid JSON: %w", err)
	}

	// Patch each step with generated data
	updated := 0
	for _, g := range generated {
		if g.CaseIdx < 0 || g.CaseIdx >= len(suite.Cases) {
			continue
		}
		if g.StepIdx < 0 || g.StepIdx >= len(suite.Cases[g.CaseIdx].Steps) {
			continue
		}
		step := &suite.Cases[g.CaseIdx].Steps[g.StepIdx]
		if len(g.Headers) > 0 {
			step.Headers = g.Headers
		}
		if g.Payload != nil {
			step.Payload = g.Payload
		}
		if len(g.QueryParams) > 0 {
			step.QueryParams = g.QueryParams
		}
		updated++
	}

	suite.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := a.dataStore.SaveTestSuite(suite.ID, &suite); err != nil {
		return nil, fmt.Errorf("failed to save suite: %w", err)
	}

	return map[string]interface{}{
		"updated":     updated,
		"total_steps": len(steps),
		"model":       resp.Model,
		"tokens_used": resp.TokensUsed,
	}, nil
}

// --- MFA Session Management ---

// ListMFASessions returns all active MFA browser sessions.
func (a *App) ListMFASessions() ([]map[string]interface{}, error) {
	sessions, err := agents.ListMFASessions()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, len(sessions))
	for i, s := range sessions {
		result[i] = map[string]interface{}{
			"domain":        s.Domain,
			"auth_provider": s.AuthProvider,
			"mfa_type":      s.MFAType,
			"username":      s.Username,
			"captured_at":   s.CapturedAt.Format(time.RFC3339),
			"expires_at":    s.ExpiresAt.Format(time.RFC3339),
			"remaining_min": int(time.Until(s.ExpiresAt).Minutes()),
		}
	}
	return result, nil
}

// DeleteMFASession removes a saved MFA session for a domain/provider.
func (a *App) DeleteMFASession(domain, provider string) error {
	return agents.DeleteMFASession(domain, provider)
}

// StartMFALogin launches a headed browser for interactive MFA login.
func (a *App) StartMFALogin(loginURL, provider, mfaType, successPattern, username string, timeoutSec int, sessionTTLHours float64) (map[string]interface{}, error) {
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if sessionTTLHours <= 0 {
		sessionTTLHours = 8
	}

	agent := a.findAgent("UITester")
	if agent == nil {
		return nil, fmt.Errorf("UITester agent not found")
	}

	job := &core.Job{
		ID:        uuid.New().String(),
		AgentName: "UITester",
		TaskType:  "ui_test",
		Params: map[string]interface{}{
			"action":                "mfa_login",
			"mfa_login_url":         loginURL,
			"auth_provider":         provider,
			"mfa_type":              mfaType,
			"mfa_success_pattern":   successPattern,
			"username":              username,
			"mfa_timeout_sec":       float64(timeoutSec),
			"mfa_session_ttl_hours": float64(sessionTTLHours),
		},
	}

	result, err := agent.Execute(context.Background(), job)
	if err != nil {
		return nil, err
	}

	return result.Data, nil
}

// resolveAuthUserToken acquires an auth header value for a single AuthUser profile.
func (a *App) resolveAuthUserToken(u *core.AuthUser) (string, error) {
	switch u.Strategy {
	case "oidc":
		if a.authMiddleware == nil {
			return "", fmt.Errorf("OIDC requested but no auth middleware configured")
		}
		scope := u.Scopes
		if scope == "" {
			scope = "openid"
		}
		req, _ := http.NewRequest("GET", "https://placeholder", nil)
		cfg := &security.AuthRequestConfig{
			Method:   security.AuthMethodOIDC,
			Provider: u.Provider,
			Scope:    scope,
		}
		if err := a.authMiddleware.Apply(req, cfg); err != nil {
			return "", err
		}
		hdr := req.Header.Get("Authorization")
		if hdr == "" {
			return "", fmt.Errorf("OIDC provider %q returned no token", u.Provider)
		}
		return hdr, nil
	case "bearer":
		if u.Token == "" {
			return "", fmt.Errorf("no token provided")
		}
		return "Bearer " + u.Token, nil
	case "basic":
		if u.Token == "" {
			return "", fmt.Errorf("no credentials provided")
		}
		return "Basic " + u.Token, nil
	case "apikey":
		// API keys are typically in a custom header; return as-is for X-API-Key
		return u.Token, nil
	default:
		return "", nil
	}
}

// findAgent looks up an agent by name from the supervisor.
func (a *App) findAgent(name string) core.Agent {
	if a.supervisor == nil {
		return nil
	}
	agents := a.supervisor.ListAgents()
	for _, ag := range agents {
		if ag.Name() == name {
			return ag
		}
	}
	return nil
}

// GetIncidents returns cluster events and alerts, cross-correlated with Jira issues.
// Now supports pagination with page (1-based) and pageSize parameters.
func (a *App) GetIncidents(source, cluster, jiraProject, priority string, page, pageSize int) map[string]interface{} {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 25
	}

	var incidents []map[string]interface{}

	// K8s warning events across all clusters
	if source == "" || source == "kubernetes" {
		for name, r := range a.k8sRunners {
			if r == nil || !r.Available() {
				continue
			}
			if cluster != "" && name != cluster {
				continue
			}
			events, err := r.GetAllEvents(a.ctx)
			if err != nil || events == "" {
				continue
			}
			lines := strings.Split(events, "\n")
			for _, line := range lines {
				if strings.Contains(line, "Warning") {
					incidents = append(incidents, map[string]interface{}{
						"source":  "kubernetes",
						"cluster": name,
						"type":    "warning",
						"message": strings.TrimSpace(line),
					})
				}
			}
		}
		// Also check primary runner if k8sRunners empty
		if len(a.k8sRunners) == 0 && a.kubectlRunner != nil && a.kubectlRunner.Available() && (cluster == "" || cluster == "primary") {
			events, err := a.kubectlRunner.GetAllEvents(a.ctx)
			if err == nil && events != "" {
				lines := strings.Split(events, "\n")
				for _, line := range lines {
					if strings.Contains(line, "Warning") {
						incidents = append(incidents, map[string]interface{}{
							"source":  "kubernetes",
							"cluster": "primary",
							"type":    "warning",
							"message": strings.TrimSpace(line),
						})
					}
				}
			}
		}
	}

	// Cross-correlate: fetch recent bug/incident Jira issues
	if source == "" || source == "jira" {
		for name, jc := range a.jiraClients {
			if jc == nil {
				continue
			}
			pk := ""
			if a.cfg != nil {
				for _, jCfg := range a.cfg.AllJiraConfigs() {
					if jCfg.Name == name {
						pk = jCfg.ProjectKey
						break
					}
				}
			}
			// Skip if user selected a specific project and this isn't it
			if jiraProject != "" && pk != jiraProject {
				continue
			}
			jql := "type = Bug AND updated >= -7d"
			if pk != "" {
				jql = fmt.Sprintf("project = %s AND type = Bug AND updated >= -7d", pk)
			}
			if priority != "" {
				jql += fmt.Sprintf(" AND priority = %q", priority)
			}
			jql += " ORDER BY priority DESC"
			sr, err := jc.SearchAllIssues(a.ctx, jql, 10)
			if err != nil || len(sr.Issues) == 0 {
				continue
			}
			for _, iss := range sr.Issues {
				incidents = append(incidents, map[string]interface{}{
					"source":   "jira",
					"instance": name,
					"project":  pk,
					"type":     "bug",
					"key":      iss.Key,
					"summary":  iss.Summary,
					"status":   iss.Status,
					"priority": iss.Priority,
					"assignee": iss.Assignee,
				})
			}
		}
	}

	// Compute stats from ALL incidents (before pagination)
	k8sCount, jiraCount := 0, 0
	for _, inc := range incidents {
		if inc["source"] == "kubernetes" {
			k8sCount++
		} else if inc["source"] == "jira" {
			jiraCount++
		}
	}

	total := len(incidents)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	return map[string]interface{}{
		"items":     incidents[start:end],
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"stats": map[string]interface{}{
			"k8s_count":  k8sCount,
			"jira_count": jiraCount,
		},
	}
}

// GetTeamMetrics returns aggregated team metrics from Jira, GitHub, and K8s.
func (a *App) GetTeamMetrics(jiraProject, githubInstance, k8sCluster string) map[string]interface{} {
	metrics := map[string]interface{}{
		"jira":   map[string]interface{}{},
		"github": map[string]interface{}{},
		"k8s":    map[string]interface{}{},
	}

	// --- Jira velocity ---
	projectKey := jiraProject
	log.Printf("[GetTeamMetrics] START jiraProject=%q githubInstance=%q k8sCluster=%q", jiraProject, githubInstance, k8sCluster)
	jc := a.jiraClientForProject(projectKey)
	log.Printf("[GetTeamMetrics] jiraClientForProject(%q) => nil=%v", projectKey, jc == nil)
	if jc == nil {
		jc = a.firstJiraClient()
		log.Printf("[GetTeamMetrics] firstJiraClient => nil=%v", jc == nil)
	}
	if jc != nil {
		log.Printf("[GetTeamMetrics] jc.Available=%v", jc.Available())
	}
	if projectKey == "" && a.cfg != nil {
		projectKey = a.cfg.Jira.ProjectKey
		log.Printf("[GetTeamMetrics] cfg.Jira.ProjectKey=%q", projectKey)
	}
	// Auto-discover project key from any configured Jira instance
	if projectKey == "" && a.cfg != nil {
		configs := a.cfg.AllJiraConfigs()
		log.Printf("[GetTeamMetrics] AllJiraConfigs count=%d", len(configs))
		for i, jCfg := range configs {
			log.Printf("[GetTeamMetrics] jiraConfig[%d] name=%q projectKey=%q", i, jCfg.Name, jCfg.ProjectKey)
			if jCfg.ProjectKey != "" {
				projectKey = jCfg.ProjectKey
				if jc == nil {
					if c, ok := a.jiraClients[jCfg.Name]; ok && c != nil && c.Available() {
						jc = c
					}
				}
				break
			}
		}
	}
	// Last resort: discover projects from the Jira API
	if projectKey == "" && jc != nil {
		log.Printf("[GetTeamMetrics] trying API project discovery...")
		if projects, err := jc.GetProjects(a.ctx); err == nil && len(projects) > 0 {
			projectKey = projects[0].Key
			log.Printf("[GetTeamMetrics] auto-discovered Jira project: %s (from %d projects)", projectKey, len(projects))
		} else if err != nil {
			log.Printf("[GetTeamMetrics] GetProjects failed: %v", err)
		} else {
			log.Printf("[GetTeamMetrics] GetProjects returned 0 projects")
		}
	}
	log.Printf("[GetTeamMetrics] FINAL jc!=nil=%v projectKey=%q => willFetchJira=%v", jc != nil, projectKey, jc != nil && projectKey != "")
	if jc != nil && projectKey != "" {
		jiraMetrics := map[string]interface{}{}
		// Recently completed
		jql := fmt.Sprintf("project = %s AND status changed to Done AFTER -7d", projectKey)
		if count, err := jc.CountIssues(a.ctx, jql); err == nil {
			jiraMetrics["completed_7d"] = count
			log.Printf("[GetTeamMetrics] completed_7d=%d", count)
		} else {
			log.Printf("[GetTeamMetrics] completed_7d ERROR: %v", err)
		}
		// Created in last 7 days
		jql = fmt.Sprintf("project = %s AND created >= -7d", projectKey)
		if count, err := jc.CountIssues(a.ctx, jql); err == nil {
			jiraMetrics["created_7d"] = count
			log.Printf("[GetTeamMetrics] created_7d=%d", count)
		} else {
			log.Printf("[GetTeamMetrics] created_7d ERROR: %v", err)
		}
		// Open issues
		jql = fmt.Sprintf("project = %s AND resolution = Unresolved", projectKey)
		if count, err := jc.CountIssues(a.ctx, jql); err == nil {
			jiraMetrics["open_total"] = count
		} else {
			log.Printf("[GetTeamMetrics] open_total ERROR: %v", err)
		}
		// In progress
		jql = fmt.Sprintf("project = %s AND status = \"In Progress\"", projectKey)
		if count, err := jc.CountIssues(a.ctx, jql); err == nil {
			jiraMetrics["in_progress"] = count
		} else {
			log.Printf("[GetTeamMetrics] in_progress ERROR: %v", err)
		}
		// Bugs open
		jql = fmt.Sprintf("project = %s AND type = Bug AND resolution = Unresolved", projectKey)
		if count, err := jc.CountIssues(a.ctx, jql); err == nil {
			jiraMetrics["open_bugs"] = count
		} else {
			log.Printf("[GetTeamMetrics] open_bugs ERROR: %v", err)
		}
		log.Printf("[GetTeamMetrics] jiraMetrics=%v", jiraMetrics)
		metrics["jira"] = jiraMetrics
	}

	// --- GitHub: PR throughput ---
	var gc *gitclient.Client
	repo := ""
	if githubInstance != "" {
		if c, ok := a.gitClients[githubInstance]; ok && c != nil && c.Available() {
			gc = c
			for _, ghCfg := range a.cfg.AllGitHubConfigs() {
				if ghCfg.Name == githubInstance {
					repo = ghCfg.Repo
					break
				}
			}
		}
	}
	if gc == nil {
		gc = a.firstGitHubClient()
		if gc != nil && a.cfg != nil {
			repo = a.cfg.GitHub.Repo
		}
	}
	if gc != nil && gc.Available() && repo != "" {
		ghMetrics := map[string]interface{}{}
		// Use Search API for real total counts (no caps)
		if count, err := gc.CountPullRequests(a.ctx, repo, "closed"); err == nil {
			ghMetrics["closed_prs_recent"] = count
		}
		if count, err := gc.CountPullRequests(a.ctx, repo, "open"); err == nil {
			ghMetrics["open_prs"] = count
		}
		if count, err := gc.CountRecentCommits(a.ctx, repo, 30); err == nil {
			ghMetrics["recent_commits"] = count
		}
		// Workflow stats: real total_count from API + success rate from fetched runs
		if totalRuns, successes, runs, err := gc.GetWorkflowRunStats(a.ctx, repo, 100); err == nil && len(runs) > 0 {
			ghMetrics["ci_success_rate"] = float64(successes) / float64(len(runs)) * 100
			ghMetrics["ci_total_runs"] = totalRuns
		}
		metrics["github"] = ghMetrics
	}

	// --- K8s health ---
	runner := a.kubectlRunner
	if k8sCluster != "" {
		if r, ok := a.k8sRunners[k8sCluster]; ok && r != nil && r.Available() {
			runner = r
		}
	}
	if runner != nil && runner.Available() {
		k8sMetrics := map[string]interface{}{}
		if pods, err := runner.GetAllPods(a.ctx); err == nil {
			running, pending, failed := 0, 0, 0
			totalRestarts := 0
			for _, p := range pods {
				switch p.Status {
				case "Running":
					running++
				case "Pending":
					pending++
				case "Failed":
					failed++
				}
				totalRestarts += p.Restarts
			}
			k8sMetrics["total_pods"] = len(pods)
			k8sMetrics["running"] = running
			k8sMetrics["pending"] = pending
			k8sMetrics["failed"] = failed
			k8sMetrics["total_restarts"] = totalRestarts
		}
		if nodes, err := runner.TopNodes(a.ctx); err == nil {
			k8sMetrics["node_count"] = len(nodes)
		}
		metrics["k8s"] = k8sMetrics
	}

	return metrics
}

// ---- Workspace Management ----

// ListWorkspaces returns all registered workspaces.
func (a *App) ListWorkspaces() []map[string]interface{} {
	if a.workspaceMgr == nil {
		return nil
	}
	wsList := a.workspaceMgr.List()
	result := make([]map[string]interface{}, len(wsList))
	for i, w := range wsList {
		result[i] = map[string]interface{}{
			"id":          w.ID,
			"name":        w.Name,
			"path":        w.Path,
			"is_default":  w.IsDefault,
			"is_git_repo": w.IsGitRepo,
			"created_at":  w.CreatedAt.Format(time.RFC3339),
			"updated_at":  w.UpdatedAt.Format(time.RFC3339),
		}
	}
	return result
}

// GetActiveWorkspace returns the currently active workspace.
func (a *App) GetActiveWorkspace() map[string]interface{} {
	if a.workspaceMgr == nil {
		return nil
	}
	w, ok := a.workspaceMgr.Active()
	if !ok {
		return nil
	}
	return map[string]interface{}{
		"id":          w.ID,
		"name":        w.Name,
		"path":        w.Path,
		"is_default":  w.IsDefault,
		"is_git_repo": w.IsGitRepo,
	}
}

// SetActiveWorkspace switches the active workspace.
func (a *App) SetActiveWorkspace(wsID string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.SetActive(wsID)
}

// CreateWorkspace creates a new local workspace.
func (a *App) CreateWorkspace(name string) (map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	w, err := a.workspaceMgr.Create(name)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":   w.ID,
		"name": w.Name,
		"path": w.Path,
	}, nil
}

// LinkExternalWorkspace adds an existing directory as a workspace (e.g. a git repo).
func (a *App) LinkExternalWorkspace(name, dirPath string) (map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	w, err := a.workspaceMgr.Link(name, dirPath)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":          w.ID,
		"name":        w.Name,
		"path":        w.Path,
		"is_git_repo": w.IsGitRepo,
	}, nil
}

// RenameWorkspace renames a workspace.
func (a *App) RenameWorkspace(wsID, newName string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.Rename(wsID, newName)
}

// DeleteWorkspace removes a workspace (does not delete external linked directories).
func (a *App) DeleteWorkspace(wsID string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.Delete(wsID)
}

// ListWorkspaceWorkflows lists all workflow files in a workspace.
func (a *App) ListWorkspaceWorkflows(wsID string) ([]map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	files, err := a.workspaceMgr.ListWorkflows(wsID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, len(files))
	for i, f := range files {
		result[i] = map[string]interface{}{
			"id":          f.ID,
			"name":        f.Name,
			"description": f.Description,
			"category":    f.Category,
			"step_count":  f.StepCount,
			"filename":    f.Filename,
			"modified_at": f.ModifiedAt.Format(time.RFC3339),
		}
	}
	return result, nil
}

// LoadWorkspaceWorkflow reads a workflow file from a workspace.
func (a *App) LoadWorkspaceWorkflow(wsID, filename string) (string, error) {
	if a.workspaceMgr == nil {
		return "", fmt.Errorf("workspace manager not initialized")
	}
	data, err := a.workspaceMgr.LoadWorkflow(wsID, filename)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ExportWorkflowToWorkspace saves a workflow definition JSON to a workspace directory.
func (a *App) ExportWorkflowToWorkspace(wsID, workflowJSON string) (string, error) {
	if a.workspaceMgr == nil {
		return "", fmt.Errorf("workspace manager not initialized")
	}
	filename, err := a.workspaceMgr.ExportWorkflow(wsID, []byte(workflowJSON))
	if err != nil {
		return "", err
	}
	return filename, nil
}

// ExportWorkflowToFile exports a workflow to an arbitrary file path using a save dialog.
func (a *App) ExportWorkflowToFile(workflowJSON string) (string, error) {
	if a.workspaceMgr == nil {
		return "", fmt.Errorf("workspace manager not initialized")
	}

	// Parse to get default filename
	var def struct {
		Name string `json:"name"`
	}
	json.Unmarshal([]byte(workflowJSON), &def)
	defaultFilename := "workflow.json"
	if def.Name != "" {
		defaultFilename = strings.ToLower(strings.ReplaceAll(def.Name, " ", "-")) + ".json"
	}

	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export Workflow",
		DefaultFilename: defaultFilename,
		Filters: []runtime.FileFilter{
			{DisplayName: "JSON Files", Pattern: "*.json"},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // user cancelled
	}

	if err := a.workspaceMgr.ExportWorkflowToPath([]byte(workflowJSON), path); err != nil {
		return "", err
	}
	return path, nil
}

// ImportWorkflowFromFile opens a file picker and imports a workflow JSON file.
func (a *App) ImportWorkflowFromFile() (string, error) {
	if a.workspaceMgr == nil {
		return "", fmt.Errorf("workspace manager not initialized")
	}

	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Import Workflow",
		Filters: []runtime.FileFilter{
			{DisplayName: "JSON Files", Pattern: "*.json"},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // user cancelled
	}

	data, err := a.workspaceMgr.ImportWorkflow(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// DeleteWorkspaceWorkflow removes a workflow file from a workspace.
func (a *App) DeleteWorkspaceWorkflow(wsID, filename string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.DeleteWorkflowFile(wsID, filename)
}

// ListWorkspaceTemplates lists template files in a workspace's templates/ dir.
func (a *App) ListWorkspaceTemplates(wsID string) ([]map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	files, err := a.workspaceMgr.ListTemplates(wsID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, len(files))
	for i, f := range files {
		result[i] = map[string]interface{}{
			"id":          f.ID,
			"name":        f.Name,
			"description": f.Description,
			"category":    f.Category,
			"step_count":  f.StepCount,
			"filename":    f.Filename,
			"modified_at": f.ModifiedAt.Format(time.RFC3339),
		}
	}
	return result, nil
}

// ListWorkspaceJobs lists job files in a workspace's jobs/ dir.
func (a *App) ListWorkspaceJobs(wsID string) ([]map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	jobs, err := a.workspaceMgr.ListJobs(wsID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, len(jobs))
	for i, j := range jobs {
		result[i] = map[string]interface{}{
			"id":            j.ID,
			"name":          j.Name,
			"template_file": j.TemplateFile,
			"template_name": j.TemplateName,
			"environment":   j.Environment,
			"params":        j.Params,
			"tags":          j.Tags,
			"filename":      j.Filename,
			"created_at":    j.CreatedAt.Format(time.RFC3339),
			"updated_at":    j.UpdatedAt.Format(time.RFC3339),
			"last_run_at":   j.LastRunAt.Format(time.RFC3339),
			"last_status":   j.LastStatus,
			"run_count":     j.RunCount,
		}
	}
	return result, nil
}

// SaveWorkspaceJob creates or updates a job in a workspace.
func (a *App) SaveWorkspaceJob(wsID, jobJSON string) (map[string]interface{}, error) {
	if a.workspaceMgr == nil {
		return nil, fmt.Errorf("workspace manager not initialized")
	}
	var job ws.JobFile
	if err := json.Unmarshal([]byte(jobJSON), &job); err != nil {
		return nil, fmt.Errorf("invalid job JSON: %w", err)
	}
	if err := a.workspaceMgr.SaveJob(wsID, &job); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id":       job.ID,
		"name":     job.Name,
		"filename": job.Filename,
	}, nil
}

// LoadWorkspaceJob reads a job file from a workspace.
func (a *App) LoadWorkspaceJob(wsID, filename string) (string, error) {
	if a.workspaceMgr == nil {
		return "", fmt.Errorf("workspace manager not initialized")
	}
	job, err := a.workspaceMgr.LoadJob(wsID, filename)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(job)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// DeleteWorkspaceJob removes a job file from a workspace.
func (a *App) DeleteWorkspaceJob(wsID, filename string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.DeleteJob(wsID, filename)
}

// UpdateWorkspaceJobStatus updates a job's run status after execution.
func (a *App) UpdateWorkspaceJobStatus(wsID, filename, status string) error {
	if a.workspaceMgr == nil {
		return fmt.Errorf("workspace manager not initialized")
	}
	return a.workspaceMgr.UpdateJobRunStatus(wsID, filename, status)
}

// GetWorkspaceGitStatus returns git information for a workspace.
func (a *App) GetWorkspaceGitStatus(wsID string) map[string]interface{} {
	if a.workspaceMgr == nil {
		return nil
	}
	return a.workspaceMgr.GitStatus(wsID)
}
