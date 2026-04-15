package engine

import (
	"sync"

	"github.com/squadlogic/squadlogic/internal/core"
)

// StateManager tracks investigation state and provides thread-safe access.
type StateManager struct {
	mu              sync.RWMutex
	investigations  map[string]*core.Investigation
	jobResults      map[string]*core.Result // jobID -> result
	agentStatuses   map[string]core.AgentStatus
}

// NewStateManager creates a new state manager.
func NewStateManager() *StateManager {
	return &StateManager{
		investigations: make(map[string]*core.Investigation),
		jobResults:     make(map[string]*core.Result),
		agentStatuses:  make(map[string]core.AgentStatus),
	}
}

// CreateInvestigation adds a new investigation.
func (sm *StateManager) CreateInvestigation(inv *core.Investigation) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.investigations[inv.ID] = inv
}

// GetInvestigation retrieves an investigation by ID.
func (sm *StateManager) GetInvestigation(id string) (*core.Investigation, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	inv, ok := sm.investigations[id]
	return inv, ok
}

// UpdateInvestigationStatus updates the status of an investigation.
func (sm *StateManager) UpdateInvestigationStatus(id string, status core.InvestigationStatus) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if inv, ok := sm.investigations[id]; ok {
		inv.Status = status
	}
}

// ListInvestigations returns all investigations.
func (sm *StateManager) ListInvestigations() []*core.Investigation {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	result := make([]*core.Investigation, 0, len(sm.investigations))
	for _, inv := range sm.investigations {
		result = append(result, inv)
	}
	return result
}

// StoreResult stores a job result.
func (sm *StateManager) StoreResult(result *core.Result) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.jobResults[result.JobID] = result

	// Also append to investigation
	for _, inv := range sm.investigations {
		for _, job := range inv.Jobs {
			if job.ID == result.JobID {
				inv.Results = append(inv.Results, result)
				break
			}
		}
	}
}

// GetResult retrieves a result by job ID.
func (sm *StateManager) GetResult(jobID string) (*core.Result, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	r, ok := sm.jobResults[jobID]
	return r, ok
}

// SetAgentStatus updates an agent's status.
func (sm *StateManager) SetAgentStatus(agentName string, status core.AgentStatus) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.agentStatuses[agentName] = status
}

// GetAgentStatus returns an agent's current status.
func (sm *StateManager) GetAgentStatus(agentName string) core.AgentStatus {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	s, ok := sm.agentStatuses[agentName]
	if !ok {
		return core.AgentStatusIdle
	}
	return s
}

// InvestigationProgress returns the job count, result count, and whether all results
// are successful for a given investigation. All reads are done under a single lock
// to avoid the race between StoreResult and checkInvestigationComplete.
func (sm *StateManager) InvestigationProgress(invID string) (jobCount, resultCount int, allSuccess bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	inv, ok := sm.investigations[invID]
	if !ok {
		return 0, 0, false
	}
	jobCount = len(inv.Jobs)
	resultCount = len(inv.Results)
	allSuccess = true
	for _, r := range inv.Results {
		if r.Status == core.AgentStatusFailed {
			allSuccess = false
			break
		}
	}
	return
}

// AllAgentStatuses returns all agent statuses.
func (sm *StateManager) AllAgentStatuses() map[string]core.AgentStatus {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	result := make(map[string]core.AgentStatus, len(sm.agentStatuses))
	for k, v := range sm.agentStatuses {
		result[k] = v
	}
	return result
}
