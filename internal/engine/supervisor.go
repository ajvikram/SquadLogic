package engine

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// Supervisor orchestrates agents, dispatches jobs, and manages investigations.
type Supervisor struct {
	mu           sync.RWMutex
	agents       map[string]core.Agent
	jobQueue     *JobQueue
	stateManager *StateManager
	eventBus     *core.EventBus
	workers      int
	cancel       context.CancelFunc
	// timeout & retry defaults
	defaultTimeout time.Duration
	defaultRetries int
	agentTimeouts  map[string]time.Duration
	// approval gate: destructive jobs wait here until approved/rejected
	pendingApprovals map[string]*approvalEntry // approvalID → entry
	approvalMu       sync.Mutex
	// kill switch: per-investigation and per-agent cancel funcs
	invCancels  map[string]context.CancelFunc // investigationID → cancel
	jobCancels  map[string]context.CancelFunc // jobID → cancel
	killedInvestigations map[string]bool       // investigationIDs that have been killed
	cancelMu    sync.Mutex
	// audit hook (set externally)
	AuditFunc func(action, actor, resource string, details map[string]interface{})
}

// approvalEntry holds a paused destructive job waiting for human approval.
type approvalEntry struct {
	request core.ApprovalRequest
	job     *core.Job
	ch      chan core.ApprovalStatus // signals approve/reject
}

// NewSupervisor creates a new supervisor.
func NewSupervisor(eventBus *core.EventBus, workers int) *Supervisor {
	if workers < 1 {
		workers = 4
	}
	return &Supervisor{
		agents:           make(map[string]core.Agent),
		jobQueue:         NewJobQueue(),
		stateManager:     NewStateManager(),
		eventBus:         eventBus,
		workers:          workers,
		defaultTimeout:   5 * time.Minute,
		defaultRetries:   0,
		agentTimeouts:    make(map[string]time.Duration),
		pendingApprovals:     make(map[string]*approvalEntry),
		invCancels:           make(map[string]context.CancelFunc),
		jobCancels:           make(map[string]context.CancelFunc),
		killedInvestigations: make(map[string]bool),
	}
}

// SetTimeoutConfig applies timeout and retry settings from config.
func (s *Supervisor) SetTimeoutConfig(defaultTimeoutSec, defaultMaxRetries int, agentTimeouts map[string]int) {
	if defaultTimeoutSec > 0 {
		s.defaultTimeout = time.Duration(defaultTimeoutSec) * time.Second
	}
	if defaultMaxRetries > 0 {
		s.defaultRetries = defaultMaxRetries
	}
	for name, sec := range agentTimeouts {
		if sec > 0 {
			s.agentTimeouts[name] = time.Duration(sec) * time.Second
		}
	}
}

// RegisterAgent adds an agent to the supervisor.
func (s *Supervisor) RegisterAgent(agent core.Agent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agents[agent.Name()] = agent
	s.stateManager.SetAgentStatus(agent.Name(), core.AgentStatusIdle)
}

// GetAgent returns a registered agent.
func (s *Supervisor) GetAgent(name string) (core.Agent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.agents[name]
	return a, ok
}

// ListAgents returns all registered agents.
func (s *Supervisor) ListAgents() []core.Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]core.Agent, 0, len(s.agents))
	for _, a := range s.agents {
		result = append(result, a)
	}
	return result
}

// Start begins processing jobs with worker goroutines.
func (s *Supervisor) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)

	for i := 0; i < s.workers; i++ {
		go s.worker(ctx, i)
	}

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventSystemLog,
		Source: "supervisor",
		Data:   map[string]interface{}{"message": fmt.Sprintf("supervisor started with %d workers", s.workers)},
	})
}

// Stop gracefully shuts down the supervisor.
func (s *Supervisor) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.jobQueue.Close()
}

// StartInvestigation creates and begins an investigation.
func (s *Supervisor) StartInvestigation(title, description, environment string, jobs []*core.Job) *core.Investigation {
	inv := &core.Investigation{
		ID:          uuid.New().String(),
		Title:       title,
		Description: description,
		Status:      core.InvestigationRunning,
		Environment: environment,
		Jobs:        jobs,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	s.stateManager.CreateInvestigation(inv)

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventInvestigationStart,
		Source: "supervisor",
		Data: map[string]interface{}{
			"investigation_id": inv.ID,
			"title":            inv.Title,
			"job_count":        len(jobs),
		},
	})

	// Enqueue jobs
	for _, job := range jobs {
		job.InvestigationID = inv.ID
		if job.ID == "" {
			job.ID = uuid.New().String()
		}
		job.CreatedAt = time.Now()

		s.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventJobQueued,
			Source: "supervisor",
			Target: job.AgentName,
			Data: map[string]interface{}{
				"job_id":     job.ID,
				"agent":      job.AgentName,
				"task_type":  job.TaskType,
			},
		})

		s.jobQueue.Enqueue(job)
	}

	return inv
}

// SubmitJob adds a single job to the queue.
func (s *Supervisor) SubmitJob(job *core.Job) {
	if job.ID == "" {
		job.ID = uuid.New().String()
	}
	job.CreatedAt = time.Now()
	s.jobQueue.Enqueue(job)
}

// StateManager returns the supervisor's state manager.
func (s *Supervisor) StateManager() *StateManager {
	return s.stateManager
}

// EventBus returns the supervisor's event bus.
func (s *Supervisor) EventBus() *core.EventBus {
	return s.eventBus
}

func (s *Supervisor) worker(ctx context.Context, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		job, ok := s.jobQueue.Dequeue()
		if !ok {
			return
		}

		s.executeJob(ctx, job)
	}
}

func (s *Supervisor) executeJob(ctx context.Context, job *core.Job) {
	s.mu.RLock()
	agent, ok := s.agents[job.AgentName]
	s.mu.RUnlock()

	if !ok {
		log.Printf("agent %q not found for job %s", job.AgentName, job.ID)
		s.stateManager.StoreResult(&core.Result{
			ID:        uuid.New().String(),
			JobID:     job.ID,
			AgentName: job.AgentName,
			Status:    core.AgentStatusFailed,
			Error:     fmt.Sprintf("agent %q not registered", job.AgentName),
			StartedAt: time.Now(),
			CompletedAt: time.Now(),
		})
		return
	}

	// Check dependencies
	for _, depID := range job.DependsOn {
		if _, exists := s.stateManager.GetResult(depID); !exists {
			// Re-enqueue with delay
			s.jobQueue.Enqueue(job)
			return
		}
	}

	// Kill switch: skip jobs whose investigation has been killed
	if job.InvestigationID != "" {
		s.cancelMu.Lock()
		killed := s.killedInvestigations[job.InvestigationID]
		s.cancelMu.Unlock()
		if killed {
			s.stateManager.StoreResult(&core.Result{
				ID:          uuid.New().String(),
				JobID:       job.ID,
				AgentName:   job.AgentName,
				Status:      core.AgentStatusKilled,
				Error:       "investigation was killed",
				StartedAt:   time.Now(),
				CompletedAt: time.Now(),
			})
			return
		}
	}

	// Approval gate: destructive jobs require human approval before execution
	if job.RiskLevel == core.RiskDestructive && job.ApprovalID == "" {
		approval := s.requestApproval(job)
		// Block until approved, rejected, or context cancelled (shutdown/kill)
		var status core.ApprovalStatus
		select {
		case status = <-approval.ch:
		case <-ctx.Done():
			// Shutdown or killed — clean up the pending approval
			s.approvalMu.Lock()
			delete(s.pendingApprovals, approval.request.ID)
			s.approvalMu.Unlock()
			s.stateManager.StoreResult(&core.Result{
				ID:          uuid.New().String(),
				JobID:       job.ID,
				AgentName:   job.AgentName,
				Status:      core.AgentStatusKilled,
				Error:       "approval cancelled: supervisor shutting down",
				StartedAt:   time.Now(),
				CompletedAt: time.Now(),
			})
			return
		}
		if status == core.ApprovalRejected {
			s.stateManager.StoreResult(&core.Result{
				ID:          uuid.New().String(),
				JobID:       job.ID,
				AgentName:   job.AgentName,
				Status:      core.AgentStatusFailed,
				Error:       "destructive action rejected by human operator",
				StartedAt:   time.Now(),
				CompletedAt: time.Now(),
			})
			s.audit("approval.rejected", "supervisor", job.ID, map[string]interface{}{
				"agent": job.AgentName, "task": job.TaskType, "risk": string(job.RiskLevel),
			})
			return
		}
		s.audit("approval.granted", "supervisor", job.ID, map[string]interface{}{
			"agent": job.AgentName, "task": job.TaskType, "risk": string(job.RiskLevel),
		})
	}

	// Emit start events
	s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusRunning)
	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventAgentStarted,
		Source: job.AgentName,
		Data: map[string]interface{}{
			"job_id":    job.ID,
			"task_type": job.TaskType,
		},
	})
	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventJobStarted,
		Source: job.AgentName,
		Data:   map[string]interface{}{"job_id": job.ID},
	})

	// Resolve timeout: job-level > agent-level > default
	timeout := s.defaultTimeout
	if agentTO, ok := s.agentTimeouts[job.AgentName]; ok {
		timeout = agentTO
	}
	if job.Timeout > 0 {
		timeout = job.Timeout
	}

	// Resolve max retries: job-level > default
	maxRetries := s.defaultRetries
	if job.MaxRetries > 0 {
		maxRetries = job.MaxRetries
	}

	// Execute with timeout
	startTime := time.Now()
	jobCtx, jobCancel := context.WithTimeout(ctx, timeout)

	// Register cancel for kill switch
	s.cancelMu.Lock()
	s.jobCancels[job.ID] = jobCancel
	s.cancelMu.Unlock()

	result, err := agent.Execute(jobCtx, job)
	jobCancel()

	// Unregister cancel
	s.cancelMu.Lock()
	delete(s.jobCancels, job.ID)
	s.cancelMu.Unlock()

	timedOut := jobCtx.Err() == context.DeadlineExceeded
	killed := jobCtx.Err() == context.Canceled && !timedOut

	if err != nil || timedOut || killed {
		errMsg := ""
		if killed {
			errMsg = fmt.Sprintf("agent %s was killed", job.AgentName)
		} else if timedOut {
			errMsg = fmt.Sprintf("agent %s timed out after %s", job.AgentName, timeout)
		} else if err != nil {
			errMsg = err.Error()
		}

		// Don't retry killed jobs
		if !killed && job.RetryCount < maxRetries {
			job.RetryCount++
			backoff := time.Duration(1<<uint(job.RetryCount-1)) * time.Second // 1s, 2s, 4s, 8s...
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			log.Printf("[supervisor] retrying job %s (attempt %d/%d) in %s: %s",
				job.ID, job.RetryCount, maxRetries, backoff, errMsg)
			s.eventBus.Publish(&core.Event{
				ID:     uuid.New().String(),
				Type:   core.EventSystemLog,
				Source: job.AgentName,
				Data: map[string]interface{}{
					"job_id":  job.ID,
					"message": fmt.Sprintf("retrying (attempt %d/%d) in %s", job.RetryCount, maxRetries, backoff),
					"error":   errMsg,
				},
			})
			s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusWaiting)
			go func() {
				time.Sleep(backoff)
				s.jobQueue.Enqueue(job)
			}()
			return
		}

		result = &core.Result{
			ID:          uuid.New().String(),
			JobID:       job.ID,
			AgentName:   job.AgentName,
			Status:      core.AgentStatusFailed,
			Error:       errMsg,
			StartedAt:   startTime,
			CompletedAt: time.Now(),
			RetryCount:  job.RetryCount,
			TimedOut:    timedOut,
		}
		if killed {
			result.Status = core.AgentStatusKilled
			s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusKilled)
			s.eventBus.Publish(&core.Event{
				ID:     uuid.New().String(),
				Type:   core.EventAgentKilled,
				Source: job.AgentName,
				Data: map[string]interface{}{
					"job_id": job.ID,
					"error":  errMsg,
				},
			})
		} else {
			s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusFailed)
			s.eventBus.Publish(&core.Event{
				ID:     uuid.New().String(),
				Type:   core.EventAgentFailed,
				Source: job.AgentName,
				Data: map[string]interface{}{
					"job_id":      job.ID,
					"error":       errMsg,
					"timed_out":   timedOut,
					"retry_count": job.RetryCount,
				},
			})
		}
	} else {
		if result.ID == "" {
			result.ID = uuid.New().String()
		}
		result.JobID = job.ID
		result.AgentName = job.AgentName
		result.StartedAt = startTime
		result.CompletedAt = time.Now()
		result.RetryCount = job.RetryCount

		s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusSuccess)
		s.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventAgentCompleted,
			Source: job.AgentName,
			Data: map[string]interface{}{
				"job_id":      job.ID,
				"duration":    result.CompletedAt.Sub(result.StartedAt).String(),
				"retry_count": job.RetryCount,
			},
		})
	}

	s.stateManager.StoreResult(result)
	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventJobCompleted,
		Source: job.AgentName,
		Data: map[string]interface{}{
			"job_id": job.ID,
			"status": string(result.Status),
		},
	})

	// Emit flow edges for inter-agent data passing
	if result.Data != nil {
		if nextAgent, ok := result.Data["next_agent"].(string); ok {
			s.eventBus.Publish(&core.Event{
				ID:     uuid.New().String(),
				Type:   core.EventFlowEdge,
				Source: job.AgentName,
				Target: nextAgent,
				Data: map[string]interface{}{
					"label": fmt.Sprintf("job:%s", job.ID),
				},
			})
		}
	}

	// Check if investigation is complete
	if job.InvestigationID != "" {
		s.checkInvestigationComplete(job.InvestigationID)
	}

	// Reset agent to idle
	s.stateManager.SetAgentStatus(job.AgentName, core.AgentStatusIdle)
}

func (s *Supervisor) checkInvestigationComplete(invID string) {
	jobCount, resultCount, allSuccess := s.stateManager.InvestigationProgress(invID)
	if jobCount == 0 || resultCount < jobCount {
		return
	}

	if allSuccess {
		s.stateManager.UpdateInvestigationStatus(invID, core.InvestigationCompleted)
		s.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventInvestigationDone,
			Source: "supervisor",
			Data:   map[string]interface{}{"investigation_id": invID},
		})
	} else {
		s.stateManager.UpdateInvestigationStatus(invID, core.InvestigationFailed)
		s.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventInvestigationFail,
			Source: "supervisor",
			Data:   map[string]interface{}{"investigation_id": invID},
		})
	}
}

// --- Approval Gate (Human-in-the-Loop) ---

// requestApproval creates an approval request for a destructive job and emits an event.
func (s *Supervisor) requestApproval(job *core.Job) *approvalEntry {
	approvalID := uuid.New().String()
	job.ApprovalID = approvalID

	entry := &approvalEntry{
		request: core.ApprovalRequest{
			ID:          approvalID,
			JobID:       job.ID,
			AgentName:   job.AgentName,
			TaskType:    job.TaskType,
			RiskLevel:   job.RiskLevel,
			Description: fmt.Sprintf("Destructive action: %s/%s", job.AgentName, job.TaskType),
			Params:      job.Params,
			Status:      core.ApprovalPending,
			RequestedAt: time.Now(),
		},
		job: job,
		ch:  make(chan core.ApprovalStatus, 1),
	}

	s.approvalMu.Lock()
	s.pendingApprovals[approvalID] = entry
	s.approvalMu.Unlock()

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventApprovalRequired,
		Source: job.AgentName,
		Data: map[string]interface{}{
			"approval_id": approvalID,
			"job_id":      job.ID,
			"agent":       job.AgentName,
			"task_type":   job.TaskType,
			"risk_level":  string(job.RiskLevel),
			"params":      job.Params,
		},
	})

	s.audit("approval.requested", "supervisor", job.ID, map[string]interface{}{
		"approval_id": approvalID,
		"agent":       job.AgentName,
		"task":        job.TaskType,
		"risk":        string(job.RiskLevel),
	})

	return entry
}

// ApproveJob grants approval for a pending destructive job.
func (s *Supervisor) ApproveJob(approvalID, approvedBy string) error {
	s.approvalMu.Lock()
	entry, ok := s.pendingApprovals[approvalID]
	if !ok {
		s.approvalMu.Unlock()
		return fmt.Errorf("approval %q not found or already resolved", approvalID)
	}
	entry.request.Status = core.ApprovalApproved
	entry.request.ResolvedAt = time.Now()
	entry.request.ResolvedBy = approvedBy
	delete(s.pendingApprovals, approvalID)
	s.approvalMu.Unlock()

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventApprovalGranted,
		Source: "supervisor",
		Data: map[string]interface{}{
			"approval_id": approvalID,
			"job_id":      entry.request.JobID,
			"approved_by": approvedBy,
		},
	})

	entry.ch <- core.ApprovalApproved
	return nil
}

// RejectJob denies a pending destructive job.
func (s *Supervisor) RejectJob(approvalID, rejectedBy string) error {
	s.approvalMu.Lock()
	entry, ok := s.pendingApprovals[approvalID]
	if !ok {
		s.approvalMu.Unlock()
		return fmt.Errorf("approval %q not found or already resolved", approvalID)
	}
	entry.request.Status = core.ApprovalRejected
	entry.request.ResolvedAt = time.Now()
	entry.request.ResolvedBy = rejectedBy
	delete(s.pendingApprovals, approvalID)
	s.approvalMu.Unlock()

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventApprovalRejected,
		Source: "supervisor",
		Data: map[string]interface{}{
			"approval_id": approvalID,
			"job_id":      entry.request.JobID,
			"rejected_by": rejectedBy,
		},
	})

	entry.ch <- core.ApprovalRejected
	return nil
}

// PendingApprovals returns all currently pending approval requests.
func (s *Supervisor) PendingApprovals() []core.ApprovalRequest {
	s.approvalMu.Lock()
	defer s.approvalMu.Unlock()
	result := make([]core.ApprovalRequest, 0, len(s.pendingApprovals))
	for _, e := range s.pendingApprovals {
		result = append(result, e.request)
	}
	return result
}

// --- Kill Switch ---

// KillInvestigation cancels all running and pending jobs for an investigation.
func (s *Supervisor) KillInvestigation(invID string) error {
	inv, ok := s.stateManager.GetInvestigation(invID)
	if !ok {
		return fmt.Errorf("investigation %q not found", invID)
	}

	// Mark investigation as killed
	s.cancelMu.Lock()
	s.killedInvestigations[invID] = true
	// Cancel all running jobs for this investigation
	for _, job := range inv.Jobs {
		if cancelFn, exists := s.jobCancels[job.ID]; exists {
			cancelFn()
		}
	}
	s.cancelMu.Unlock()

	s.stateManager.UpdateInvestigationStatus(invID, core.InvestigationCancelled)

	s.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventInvestigationKill,
		Source: "supervisor",
		Data:   map[string]interface{}{"investigation_id": invID},
	})

	s.audit("investigation.killed", "supervisor", invID, map[string]interface{}{
		"title": inv.Title,
	})

	return nil
}

// KillJob cancels a specific running job.
func (s *Supervisor) KillJob(jobID string) error {
	s.cancelMu.Lock()
	cancelFn, ok := s.jobCancels[jobID]
	s.cancelMu.Unlock()

	if !ok {
		return fmt.Errorf("job %q not running or not found", jobID)
	}

	cancelFn()

	s.audit("job.killed", "supervisor", jobID, nil)
	return nil
}

// audit is a helper that calls the external audit function if set.
func (s *Supervisor) audit(action, actor, resource string, details map[string]interface{}) {
	if s.AuditFunc != nil {
		s.AuditFunc(action, actor, resource, details)
	}
}
