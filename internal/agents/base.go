package agents

import (
	"context"
	"sync"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/confluence"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/gitclient"
	"github.com/squadlogic/squadlogic/internal/jira"
	"github.com/squadlogic/squadlogic/internal/kubectl"
	"github.com/squadlogic/squadlogic/internal/llm"
	"github.com/squadlogic/squadlogic/internal/security"
	"github.com/squadlogic/squadlogic/internal/store"
	"github.com/squadlogic/squadlogic/internal/utils"
)

// Deps holds shared dependencies injected into agents.
type Deps struct {
	Config     *config.Config
	CredStore  *security.CredentialStore
	AuthMW     *security.AuthMiddleware
	HTTP       *utils.HTTPClient
	LLM        *llm.Client
	Kubectl    *kubectl.Runner
	JiraMap    map[string]*jira.Client
	ConfluMap  map[string]*confluence.Client
	GitHubMap  map[string]*gitclient.Client
	Store      *store.Store
}

// BaseAgent provides shared functionality for all agents.
type BaseAgent struct {
	mu          sync.RWMutex
	name        string
	description string
	status      core.AgentStatus
	caps        []string
	eventBus    *core.EventBus
	deps        *Deps
}

// NewBaseAgent creates a base agent.
func NewBaseAgent(name, description string, caps []string, eventBus *core.EventBus, deps *Deps) BaseAgent {
	return BaseAgent{
		name:        name,
		description: description,
		status:      core.AgentStatusIdle,
		caps:        caps,
		eventBus:    eventBus,
		deps:        deps,
	}
}

func (b *BaseAgent) Name() string        { return b.name }
func (b *BaseAgent) Description() string  { return b.description }
func (b *BaseAgent) Capabilities() []string { return b.caps }

func (b *BaseAgent) Status() core.AgentStatus {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.status
}

func (b *BaseAgent) setStatus(s core.AgentStatus) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = s
}

func (b *BaseAgent) emitProgress(ctx context.Context, progress float64, message string) {
	if b.eventBus == nil {
		return
	}
	_ = ctx
	b.eventBus.Publish(&core.Event{
		Type:   core.EventAgentProgress,
		Source: b.name,
		Data: map[string]interface{}{
			"progress": progress,
			"message":  message,
		},
	})
}
