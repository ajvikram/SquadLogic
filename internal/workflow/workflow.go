package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/engine"
	"github.com/squadlogic/squadlogic/internal/skills"
	"github.com/squadlogic/squadlogic/internal/store"
)

// StepCondition defines when a step should run.
type StepCondition string

const (
	CondAlways       StepCondition = "always"         // run regardless of previous
	CondPrevSuccess  StepCondition = "prev_success"   // only if previous step succeeded
	CondPrevFailed   StepCondition = "prev_failed"    // only if previous step failed
	CondAllSuccess   StepCondition = "all_success"    // only if ALL prior steps succeeded
)

// Step defines one agent action within a workflow.
type Step struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Agent      string                 `json:"agent"`
	TaskType   string                 `json:"task_type"`
	Params     map[string]interface{} `json:"params"`
	Condition  StepCondition          `json:"condition"`   // when to run (default: prev_success)
	OnFailure  string                 `json:"on_failure"`  // "stop" (default), "continue", "skip_to:<step_id>"
	PassData   map[string]string      `json:"pass_data"`   // map output keys → next step param keys
	Assertions []Assertion            `json:"assertions,omitempty"`
	SkillRef   string                 `json:"skill_ref,omitempty"` // optional: resolve agent/task/params from a saved skill
	RiskLevel  core.ActionRisk        `json:"risk_level,omitempty"` // three-tier risk classification for this step
	// Visual builder layout
	X int `json:"x,omitempty"`
	Y int `json:"y,omitempty"`
}

// Assertion defines a condition to verify after a step executes.
type Assertion struct {
	Field    string `json:"field"`    // e.g. "status_code", "body.id", "response_time", "row_count"
	Operator string `json:"operator"` // "==", "!=", ">", "<", ">=", "<=", "contains", "not_contains", "matches", "exists"
	Value    string `json:"value"`    // expected value (string comparison)
	Label    string `json:"label,omitempty"` // human-readable label
}

// EnvProfile is a named set of variable values for running workflows against different environments.
type EnvProfile struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Variables map[string]string `json:"variables"` // e.g. base_url, db_conn, namespace
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// StepBlock describes a friendly reusable step type for the visual builder palette.
type StepBlock struct {
	Type        string            `json:"type"`        // unique block type ID
	Label       string            `json:"label"`       // display name
	Icon        string            `json:"icon"`        // emoji
	Agent       string            `json:"agent"`       // underlying agent
	TaskType    string            `json:"task_type"`   // underlying task_type
	Category    string            `json:"category"`    // "http", "ui", "db", "k8s", "security", "control", "integration"
	Description string            `json:"description"` // tooltip
	ParamDefs   map[string]string `json:"param_defs"`  // param_key → placeholder hint
	Color       string            `json:"color"`       // hex color for visual builder
}

// Definition is a reusable workflow template.
type Definition struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"` // "e2e", "api", "ui", "smoke", "security", "custom"
	Steps       []Step `json:"steps"`
	Params      map[string]ParamDef `json:"params"` // user-supplied variables
}

// ParamDef defines a workflow-level parameter placeholder.
type ParamDef struct {
	Label       string `json:"label"`
	Type        string `json:"type"` // "string", "number", "boolean", "select"
	Default     string `json:"default"`
	Required    bool   `json:"required"`
	Options     []string `json:"options,omitempty"` // for select type
	Placeholder string `json:"placeholder"`
}

// RunStatus tracks workflow execution state.
type RunStatus string

const (
	RunPending   RunStatus = "pending"
	RunRunning   RunStatus = "running"
	RunCompleted RunStatus = "completed"
	RunFailed    RunStatus = "failed"
	RunStopped   RunStatus = "stopped"
)

// StepResult captures one step's outcome.
type StepResult struct {
	StepID      string                 `json:"step_id"`
	StepName    string                 `json:"step_name"`
	Agent       string                 `json:"agent"`
	Status      string                 `json:"status"` // "success", "failed", "skipped"
	Data        map[string]interface{} `json:"data"`
	Error       string                 `json:"error,omitempty"`
	StartedAt   time.Time              `json:"started_at"`
	CompletedAt time.Time              `json:"completed_at"`
	DurationMs  int64                  `json:"duration_ms"`
}

// Run is one execution of a workflow.
type Run struct {
	ID            string                 `json:"id"`
	WorkflowID    string                 `json:"workflow_id"`
	WorkflowName  string                 `json:"workflow_name"`
	Status        RunStatus              `json:"status"`
	Environment   string                 `json:"environment"`
	Params        map[string]interface{} `json:"params"` // user-supplied values
	StepResults   []StepResult           `json:"step_results"`
	CurrentStep   int                    `json:"current_step"`
	TotalSteps    int                    `json:"total_steps"`
	StartedAt     time.Time              `json:"started_at"`
	CompletedAt   time.Time              `json:"completed_at"`
	DurationMs    int64                  `json:"duration_ms"`
}

// Runner executes workflows step-by-step, passing data between agents.
type Runner struct {
	mu             sync.RWMutex
	supervisor     *engine.Supervisor
	eventBus       *core.EventBus
	definitions    map[string]*Definition
	runs           map[string]*Run
	jobs           map[string]*Job
	store          *store.Store          // optional – nil means in-memory only
	skillRegistry  *skills.Registry      // optional – enables skill_ref resolution in steps
}

// NewRunner creates a workflow runner.
func NewRunner(supervisor *engine.Supervisor, eventBus *core.EventBus) *Runner {
	r := &Runner{
		supervisor:  supervisor,
		eventBus:    eventBus,
		definitions: make(map[string]*Definition),
		runs:        make(map[string]*Run),
		jobs:        make(map[string]*Job),
	}
	r.registerBuiltins()
	return r
}

// SetStore attaches a persistent store and loads saved custom workflows from disk.
func (r *Runner) SetStore(s *store.Store) {
	r.store = s
	r.loadFromDisk()
	r.loadJobsFromDisk()
}

// SetSkillRegistry attaches the skill registry so workflow steps can reference saved skills.
func (r *Runner) SetSkillRegistry(reg *skills.Registry) {
	r.skillRegistry = reg
}

// loadFromDisk loads all persisted custom workflow definitions.
func (r *Runner) loadFromDisk() {
	if r.store == nil {
		return
	}
	ids, err := r.store.ListWorkflows()
	if err != nil {
		log.Printf("workflow: failed to list stored workflows: %v", err)
		return
	}
	for _, id := range ids {
		var def Definition
		if err := r.store.LoadWorkflow(id, &def); err != nil {
			log.Printf("workflow: failed to load workflow %s: %v", id, err)
			continue
		}
		r.mu.Lock()
		r.definitions[def.ID] = &def
		r.mu.Unlock()
		log.Printf("workflow: loaded persisted workflow %s (%s)", def.ID, def.Name)
	}
}

// RegisterWorkflow stores a workflow definition.
func (r *Runner) RegisterWorkflow(def *Definition) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if def.ID == "" {
		def.ID = uuid.New().String()
	}
	r.definitions[def.ID] = def
}

// ListWorkflows returns all workflow definitions.
func (r *Runner) ListWorkflows() []*Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Definition, 0, len(r.definitions))
	for _, d := range r.definitions {
		result = append(result, d)
	}
	return result
}

// GetWorkflow returns a single definition.
func (r *Runner) GetWorkflow(id string) (*Definition, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.definitions[id]
	return d, ok
}

// GetRun returns a workflow run by ID.
func (r *Runner) GetRun(id string) (*Run, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.runs[id]
	return run, ok
}

// ListRuns returns all workflow runs.
func (r *Runner) ListRuns() []*Run {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Run, 0, len(r.runs))
	for _, run := range r.runs {
		result = append(result, run)
	}
	return result
}

// Execute runs a workflow asynchronously. Returns the run ID immediately.
func (r *Runner) Execute(ctx context.Context, workflowID, environment string, params map[string]interface{}) (string, error) {
	def, ok := r.GetWorkflow(workflowID)
	if !ok {
		return "", fmt.Errorf("workflow %q not found", workflowID)
	}

	run := &Run{
		ID:           uuid.New().String(),
		WorkflowID:   workflowID,
		WorkflowName: def.Name,
		Status:       RunRunning,
		Environment:  environment,
		Params:       params,
		TotalSteps:   len(def.Steps),
		StartedAt:    time.Now(),
	}

	r.mu.Lock()
	r.runs[run.ID] = run
	r.mu.Unlock()

	r.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventType("workflow.started"),
		Source: "workflow_runner",
		Data: map[string]interface{}{
			"run_id":        run.ID,
			"workflow_id":   workflowID,
			"workflow_name": def.Name,
			"total_steps":   len(def.Steps),
		},
	})

	go r.executeSteps(ctx, def, run)

	return run.ID, nil
}

func (r *Runner) executeSteps(ctx context.Context, def *Definition, run *Run) {
	prevResult := (*StepResult)(nil)

	for i, step := range def.Steps {
		select {
		case <-ctx.Done():
			r.setRunStatus(run, RunStopped)
			return
		default:
		}

		r.mu.Lock()
		run.CurrentStep = i + 1
		r.mu.Unlock()

		// Evaluate condition
		if !r.shouldRun(step.Condition, prevResult, run) {
			sr := StepResult{
				StepID:      step.ID,
				StepName:    step.Name,
				Agent:       step.Agent,
				Status:      "skipped",
				StartedAt:   time.Now(),
				CompletedAt: time.Now(),
			}
			r.mu.Lock()
			run.StepResults = append(run.StepResults, sr)
			r.mu.Unlock()

			r.eventBus.Publish(&core.Event{
				ID:     uuid.New().String(),
				Type:   core.EventType("workflow.step_skipped"),
				Source: "workflow_runner",
				Data:   map[string]interface{}{"run_id": run.ID, "step": step.Name, "index": i},
			})
			continue
		}

		// Build params: merge workflow-level params, step params, and passed data from previous step
		mergedParams := r.buildParams(step, run.Params, prevResult)

		r.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventType("workflow.step_started"),
			Source: "workflow_runner",
			Data:   map[string]interface{}{"run_id": run.ID, "step": step.Name, "agent": step.Agent, "index": i},
		})

		// Execute as a single-job investigation
		sr := r.executeStep(ctx, step, mergedParams, run.Environment)

		r.mu.Lock()
		run.StepResults = append(run.StepResults, sr)
		r.mu.Unlock()

		evType := "workflow.step_completed"
		if sr.Status == "failed" {
			evType = "workflow.step_failed"
		}
		r.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventType(evType),
			Source: "workflow_runner",
			Data: map[string]interface{}{
				"run_id":      run.ID,
				"step":        sr.StepName,
				"agent":       sr.Agent,
				"status":      sr.Status,
				"duration_ms": sr.DurationMs,
				"index":       i,
			},
		})

		prevResult = &sr

		// Handle failure
		if sr.Status == "failed" {
			onFail := step.OnFailure
			if onFail == "" {
				onFail = "stop"
			}
			switch {
			case onFail == "stop":
				r.setRunStatus(run, RunFailed)
				return
			case onFail == "continue":
				// keep going
			case strings.HasPrefix(onFail, "skip_to:"):
				// Skip ahead — not implemented yet, treat as continue
			}
		}
	}

	// All steps done
	allOK := true
	for _, sr := range run.StepResults {
		if sr.Status == "failed" {
			allOK = false
			break
		}
	}
	if allOK {
		r.setRunStatus(run, RunCompleted)
	} else {
		r.setRunStatus(run, RunFailed)
	}
}

func (r *Runner) shouldRun(cond StepCondition, prev *StepResult, run *Run) bool {
	if cond == "" || cond == CondAlways {
		return true
	}
	if prev == nil {
		return true // first step always runs
	}
	switch cond {
	case CondPrevSuccess:
		return prev.Status == "success"
	case CondPrevFailed:
		return prev.Status == "failed"
	case CondAllSuccess:
		for _, sr := range run.StepResults {
			if sr.Status == "failed" {
				return false
			}
		}
		return true
	}
	return true
}

func (r *Runner) buildParams(step Step, workflowParams map[string]interface{}, prev *StepResult) map[string]interface{} {
	merged := make(map[string]interface{})

	// Start with step's own params
	for k, v := range step.Params {
		merged[k] = v
	}

	// Substitute {{param_name}} placeholders from workflow params
	for k, v := range merged {
		if s, ok := v.(string); ok && strings.Contains(s, "{{") {
			for pk, pv := range workflowParams {
				s = strings.ReplaceAll(s, "{{"+pk+"}}", fmt.Sprintf("%v", pv))
			}
			merged[k] = s
		}
	}

	// Pass data from previous step result
	if prev != nil && prev.Data != nil && step.PassData != nil {
		for fromKey, toKey := range step.PassData {
			if val, ok := prev.Data[fromKey]; ok {
				merged[toKey] = val
			}
		}
	}

	return merged
}

func (r *Runner) executeStep(ctx context.Context, step Step, params map[string]interface{}, env string) StepResult {
	start := time.Now()

	agentName := step.Agent
	taskType := step.TaskType

	// Resolve skill reference: merge skill config and override agent/task_type
	if step.SkillRef != "" && r.skillRegistry != nil {
		skill, ok := r.skillRegistry.Get(step.SkillRef)
		if !ok {
			return StepResult{
				StepID: step.ID, StepName: step.Name, Agent: agentName,
				Status: "failed", Error: fmt.Sprintf("skill %q not found", step.SkillRef),
				StartedAt: start, CompletedAt: time.Now(),
				DurationMs: time.Since(start).Milliseconds(),
			}
		}
		agentName = skill.AgentName
		if tt, _ := skill.Config["task_type"].(string); tt != "" {
			taskType = tt
		}
		// Merge skill config into params (step params take precedence)
		for k, v := range skill.Config {
			if k == "task_type" {
				continue
			}
			if _, exists := params[k]; !exists {
				params[k] = v
			}
		}
	}

	job := &core.Job{
		ID:          uuid.New().String(),
		AgentName:   agentName,
		TaskType:    taskType,
		Params:      params,
		Environment: env,
		CreatedAt:   time.Now(),
		RiskLevel:   step.RiskLevel,
	}

	// Look up agent and execute directly (not via supervisor queue, to maintain ordering)
	agent, ok := r.supervisor.GetAgent(agentName)
	if !ok {
		return StepResult{
			StepID:      step.ID,
			StepName:    step.Name,
			Agent:       agentName,
			Status:      "failed",
			Error:       fmt.Sprintf("agent %q not registered", agentName),
			StartedAt:   start,
			CompletedAt: time.Now(),
			DurationMs:  time.Since(start).Milliseconds(),
		}
	}

	result, err := agent.Execute(ctx, job)
	end := time.Now()

	if err != nil {
		return StepResult{
			StepID:      step.ID,
			StepName:    step.Name,
			Agent:       agentName,
			Status:      "failed",
			Error:       err.Error(),
			StartedAt:   start,
			CompletedAt: end,
			DurationMs:  end.Sub(start).Milliseconds(),
		}
	}

	status := "success"
	if result.Status == core.AgentStatusFailed {
		status = "failed"
	}

	sr := StepResult{
		StepID:      step.ID,
		StepName:    step.Name,
		Agent:       agentName,
		Status:      status,
		Data:        result.Data,
		Error:       result.Error,
		StartedAt:   start,
		CompletedAt: end,
		DurationMs:  end.Sub(start).Milliseconds(),
	}

	// Evaluate assertions (only if step succeeded — no point asserting on failed steps)
	if sr.Status == "success" && len(step.Assertions) > 0 {
		for _, a := range step.Assertions {
			if err := evaluateAssertion(a, sr.Data); err != nil {
				sr.Status = "failed"
				sr.Error = fmt.Sprintf("assertion failed: %s", err)
				break
			}
		}
	}

	return sr
}

// evaluateAssertion checks a single assertion against step output data.
func evaluateAssertion(a Assertion, data map[string]interface{}) error {
	if data == nil {
		return fmt.Errorf("%s: no output data to assert on", a.Field)
	}

	rawVal, ok := data[a.Field]
	if !ok {
		if a.Operator == "exists" {
			return fmt.Errorf("%s: field does not exist", a.Field)
		}
		return fmt.Errorf("%s: field not found in output", a.Field)
	}

	if a.Operator == "exists" {
		return nil // field exists, assertion passes
	}

	actual := fmt.Sprintf("%v", rawVal)
	expected := a.Value

	switch a.Operator {
	case "==", "equals":
		if actual != expected {
			return fmt.Errorf("%s: expected %q, got %q", a.Field, expected, actual)
		}
	case "!=", "not_equals":
		if actual == expected {
			return fmt.Errorf("%s: expected not %q, but got it", a.Field, expected)
		}
	case "contains":
		if !strings.Contains(actual, expected) {
			return fmt.Errorf("%s: %q does not contain %q", a.Field, actual, expected)
		}
	case "not_contains":
		if strings.Contains(actual, expected) {
			return fmt.Errorf("%s: %q should not contain %q", a.Field, actual, expected)
		}
	case ">", "greater_than":
		av, ae := parseFloat(actual)
		ev, ee := parseFloat(expected)
		if ae != nil || ee != nil {
			return fmt.Errorf("%s: cannot compare non-numeric values (%q > %q)", a.Field, actual, expected)
		}
		if av <= ev {
			return fmt.Errorf("%s: %v is not greater than %v", a.Field, av, ev)
		}
	case "<", "less_than":
		av, ae := parseFloat(actual)
		ev, ee := parseFloat(expected)
		if ae != nil || ee != nil {
			return fmt.Errorf("%s: cannot compare non-numeric values (%q < %q)", a.Field, actual, expected)
		}
		if av >= ev {
			return fmt.Errorf("%s: %v is not less than %v", a.Field, av, ev)
		}
	case ">=":
		av, ae := parseFloat(actual)
		ev, ee := parseFloat(expected)
		if ae != nil || ee != nil {
			return fmt.Errorf("%s: cannot compare non-numeric values", a.Field)
		}
		if av < ev {
			return fmt.Errorf("%s: %v is not >= %v", a.Field, av, ev)
		}
	case "<=":
		av, ae := parseFloat(actual)
		ev, ee := parseFloat(expected)
		if ae != nil || ee != nil {
			return fmt.Errorf("%s: cannot compare non-numeric values", a.Field)
		}
		if av > ev {
			return fmt.Errorf("%s: %v is not <= %v", a.Field, av, ev)
		}
	case "matches":
		matched, err := regexp.MatchString(expected, actual)
		if err != nil {
			return fmt.Errorf("%s: invalid regex %q: %v", a.Field, expected, err)
		}
		if !matched {
			return fmt.Errorf("%s: %q does not match pattern %q", a.Field, actual, expected)
		}
	default:
		return fmt.Errorf("unknown assertion operator %q", a.Operator)
	}
	return nil
}

// parseFloat converts a string to float64.
func parseFloat(s string) (float64, error) {
	var f float64
	_, err := fmt.Sscanf(s, "%f", &f)
	return f, err
}

func (r *Runner) setRunStatus(run *Run, status RunStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run.Status = status
	run.CompletedAt = time.Now()
	run.DurationMs = run.CompletedAt.Sub(run.StartedAt).Milliseconds()

	r.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventType("workflow." + string(status)),
		Source: "workflow_runner",
		Data: map[string]interface{}{
			"run_id":        run.ID,
			"workflow_name": run.WorkflowName,
			"status":        string(status),
			"duration_ms":   run.DurationMs,
		},
	})

	// Persist completed/failed runs to disk
	if r.store != nil && (status == RunCompleted || status == RunFailed) {
		if err := r.store.SaveRun(run.ID, run); err != nil {
			log.Printf("workflow: failed to persist run %s: %v", run.ID, err)
		}
	}
}

// SaveWorkflow persists a custom workflow from JSON.
func (r *Runner) SaveWorkflow(jsonData []byte) (*Definition, error) {
	var def Definition
	if err := json.Unmarshal(jsonData, &def); err != nil {
		return nil, fmt.Errorf("invalid workflow JSON: %w", err)
	}
	if def.Name == "" {
		return nil, fmt.Errorf("workflow name is required")
	}
	if len(def.Steps) == 0 {
		return nil, fmt.Errorf("workflow must have at least one step")
	}
	for i := range def.Steps {
		if def.Steps[i].ID == "" {
			def.Steps[i].ID = fmt.Sprintf("step_%d", i+1)
		}
	}
	if def.Category == "" {
		def.Category = "custom"
	}
	r.RegisterWorkflow(&def)

	// Persist custom workflows to disk (skip built-in)
	if r.store != nil && !strings.HasPrefix(def.ID, "builtin-") {
		if err := r.store.SaveWorkflow(def.ID, &def); err != nil {
			log.Printf("workflow: failed to persist workflow %s: %v", def.ID, err)
		}
	}

	return &def, nil
}

// DeleteWorkflow removes a definition (only custom ones).
func (r *Runner) DeleteWorkflow(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.definitions[id]; !ok {
		return fmt.Errorf("workflow %q not found", id)
	}
	delete(r.definitions, id)

	// Remove from disk
	if r.store != nil {
		if err := r.store.DeleteWorkflow(id); err != nil {
			log.Printf("workflow: failed to delete workflow %s from disk: %v", id, err)
		}
	}

	return nil
}

// ValidationIssue describes a problem found during dry-run validation.
type ValidationIssue struct {
	StepIndex int    `json:"step_index"`
	StepName  string `json:"step_name"`
	Severity  string `json:"severity"` // "error" or "warning"
	Message   string `json:"message"`
}

// DryRunResult is returned by DryRun to show validation results without executing.
type DryRunResult struct {
	WorkflowID   string            `json:"workflow_id"`
	WorkflowName string            `json:"workflow_name"`
	TotalSteps   int               `json:"total_steps"`
	Issues       []ValidationIssue `json:"issues"`
	Valid        bool              `json:"valid"`
}

// DryRun validates a workflow without executing it. Checks that all agents exist,
// required workflow params are supplied, and step configuration is sane.
func (r *Runner) DryRun(workflowID string, params map[string]interface{}) (*DryRunResult, error) {
	def, ok := r.GetWorkflow(workflowID)
	if !ok {
		return nil, fmt.Errorf("workflow %q not found", workflowID)
	}

	result := &DryRunResult{
		WorkflowID:   def.ID,
		WorkflowName: def.Name,
		TotalSteps:   len(def.Steps),
		Valid:        true,
	}

	// Check required workflow params
	for name, pd := range def.Params {
		if pd.Required {
			if _, ok := params[name]; !ok {
				result.Issues = append(result.Issues, ValidationIssue{
					StepIndex: -1,
					StepName:  "(workflow)",
					Severity:  "error",
					Message:   fmt.Sprintf("required parameter %q is missing", name),
				})
			}
		}
	}

	// Validate each step
	for i, step := range def.Steps {
		// Check agent exists
		if _, ok := r.supervisor.GetAgent(step.Agent); !ok {
			result.Issues = append(result.Issues, ValidationIssue{
				StepIndex: i,
				StepName:  step.Name,
				Severity:  "error",
				Message:   fmt.Sprintf("agent %q is not registered (disabled or unknown)", step.Agent),
			})
		}

		// Check step name
		if step.Name == "" {
			result.Issues = append(result.Issues, ValidationIssue{
				StepIndex: i,
				StepName:  step.ID,
				Severity:  "warning",
				Message:   "step has no name",
			})
		}

		// Check task type
		if step.TaskType == "" {
			result.Issues = append(result.Issues, ValidationIssue{
				StepIndex: i,
				StepName:  step.Name,
				Severity:  "warning",
				Message:   "step has no task_type specified",
			})
		}

		// Check condition is valid
		switch step.Condition {
		case "", CondAlways, CondPrevSuccess, CondPrevFailed, CondAllSuccess:
			// valid
		default:
			result.Issues = append(result.Issues, ValidationIssue{
				StepIndex: i,
				StepName:  step.Name,
				Severity:  "error",
				Message:   fmt.Sprintf("invalid condition %q", step.Condition),
			})
		}

		// Check on_failure is valid
		switch {
		case step.OnFailure == "" || step.OnFailure == "stop" || step.OnFailure == "continue":
			// valid
		case strings.HasPrefix(step.OnFailure, "skip_to:"):
			target := strings.TrimPrefix(step.OnFailure, "skip_to:")
			found := false
			for _, s := range def.Steps {
				if s.ID == target {
					found = true
					break
				}
			}
			if !found {
				result.Issues = append(result.Issues, ValidationIssue{
					StepIndex: i,
					StepName:  step.Name,
					Severity:  "error",
					Message:   fmt.Sprintf("on_failure skip_to target %q not found", target),
				})
			}
		default:
			result.Issues = append(result.Issues, ValidationIssue{
				StepIndex: i,
				StepName:  step.Name,
				Severity:  "warning",
				Message:   fmt.Sprintf("unrecognized on_failure value %q", step.OnFailure),
			})
		}

		// Check unresolved param placeholders
		for k, v := range step.Params {
			if s, ok := v.(string); ok && strings.Contains(s, "{{") {
				// Extract placeholder names and check if they're in params
				for _, pk := range extractPlaceholders(s) {
					if _, ok := params[pk]; !ok {
						result.Issues = append(result.Issues, ValidationIssue{
							StepIndex: i,
							StepName:  step.Name,
							Severity:  "warning",
							Message:   fmt.Sprintf("param %q references placeholder {{%s}} which is not supplied", k, pk),
						})
					}
				}
			}
		}
	}

	for _, issue := range result.Issues {
		if issue.Severity == "error" {
			result.Valid = false
			break
		}
	}

	return result, nil
}

// extractPlaceholders returns all {{name}} placeholder names from a string.
func extractPlaceholders(s string) []string {
	var names []string
	for {
		start := strings.Index(s, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], "}}")
		if end < 0 {
			break
		}
		name := s[start+2 : start+end]
		if name != "" {
			names = append(names, name)
		}
		s = s[start+end+2:]
	}
	return names
}

// registerBuiltins loads the built-in workflow templates.
func (r *Runner) registerBuiltins() {
	for _, def := range BuiltinWorkflows() {
		r.RegisterWorkflow(def)
		log.Printf("registered built-in workflow: %s", def.Name)
	}
}

// ---- Workflow Jobs ----
// A Job is a saved workflow + filled-in parameters + environment, ready for easy rerun.

// Job is a saved workflow execution configuration — a template instantiation
// with all parameters filled in, ready to be re-run on demand.
type Job struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	WorkflowID   string                 `json:"workflow_id"`
	WorkflowName string                 `json:"workflow_name"`
	Environment  string                 `json:"environment"`
	Params       map[string]interface{} `json:"params"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
	LastRunID    string                 `json:"last_run_id,omitempty"`
	LastRunAt    time.Time              `json:"last_run_at,omitempty"`
	LastStatus   string                 `json:"last_status,omitempty"` // completed, failed, running
	RunCount     int                    `json:"run_count"`
}

// SaveJob creates or updates a saved workflow job.
func (r *Runner) SaveJob(job *Job) error {
	if job.ID == "" {
		job.ID = uuid.New().String()
	}
	if job.Name == "" {
		return fmt.Errorf("job name is required")
	}
	// Validate the workflow exists
	if _, ok := r.GetWorkflow(job.WorkflowID); !ok {
		return fmt.Errorf("workflow %q not found", job.WorkflowID)
	}
	job.UpdatedAt = time.Now()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = job.UpdatedAt
	}

	r.mu.Lock()
	r.jobs[job.ID] = job
	r.mu.Unlock()

	if r.store != nil {
		if err := r.store.SaveJob(job.ID, job); err != nil {
			log.Printf("workflow: failed to persist job %s: %v", job.ID, err)
		}
	}
	return nil
}

// GetJob returns a job by ID.
func (r *Runner) GetJob(id string) (*Job, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	j, ok := r.jobs[id]
	return j, ok
}

// ListJobs returns all saved jobs.
func (r *Runner) ListJobs() []*Job {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Job, 0, len(r.jobs))
	for _, j := range r.jobs {
		result = append(result, j)
	}
	return result
}

// DeleteJob removes a saved job.
func (r *Runner) DeleteJob(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.jobs[id]; !ok {
		return fmt.Errorf("job %q not found", id)
	}
	delete(r.jobs, id)
	if r.store != nil {
		if err := r.store.DeleteJob(id); err != nil {
			log.Printf("workflow: failed to delete job %s from disk: %v", id, err)
		}
	}
	return nil
}

// RunJob executes a saved job — runs the workflow with the job's saved params and environment.
// Returns the new run ID.
func (r *Runner) RunJob(ctx context.Context, jobID string) (string, error) {
	job, ok := r.GetJob(jobID)
	if !ok {
		return "", fmt.Errorf("job %q not found", jobID)
	}
	runID, err := r.Execute(ctx, job.WorkflowID, job.Environment, job.Params)
	if err != nil {
		return "", fmt.Errorf("run job %q: %w", job.Name, err)
	}

	// Update job metadata
	r.mu.Lock()
	job.LastRunID = runID
	job.LastRunAt = time.Now()
	job.LastStatus = string(RunRunning)
	job.RunCount++
	r.mu.Unlock()

	// Persist updated job
	if r.store != nil {
		if err := r.store.SaveJob(job.ID, job); err != nil {
			log.Printf("workflow: failed to persist job %s after run: %v", job.ID, err)
		}
	}

	// Watch for run completion to update last_status
	go r.watchJobRun(job, runID)

	return runID, nil
}

// watchJobRun polls a run until it completes and updates the job's last_status.
func (r *Runner) watchJobRun(job *Job, runID string) {
	for i := 0; i < 600; i++ { // max 10 minutes (600 * 1s)
		time.Sleep(1 * time.Second)
		run, ok := r.GetRun(runID)
		if !ok {
			return
		}
		if run.Status == RunCompleted || run.Status == RunFailed || run.Status == RunStopped {
			r.mu.Lock()
			job.LastStatus = string(run.Status)
			r.mu.Unlock()
			if r.store != nil {
				if err := r.store.SaveJob(job.ID, job); err != nil {
					log.Printf("workflow: failed to update job %s status: %v", job.ID, err)
				}
			}
			return
		}
	}
}

// loadJobsFromDisk loads all persisted jobs on startup.
func (r *Runner) loadJobsFromDisk() {
	if r.store == nil {
		return
	}
	ids, err := r.store.ListJobs()
	if err != nil {
		log.Printf("workflow: failed to list stored jobs: %v", err)
		return
	}
	for _, id := range ids {
		var job Job
		if err := r.store.LoadJob(id, &job); err != nil {
			log.Printf("workflow: failed to load job %s: %v", id, err)
			continue
		}
		r.mu.Lock()
		r.jobs[job.ID] = &job
		r.mu.Unlock()
		log.Printf("workflow: loaded persisted job %s (%s)", job.ID, job.Name)
	}
}

// ---- Environment Profiles ----

// SaveEnvProfile persists an environment profile.
func (r *Runner) SaveEnvProfile(profile *EnvProfile) error {
	if profile.ID == "" {
		profile.ID = uuid.New().String()
	}
	if profile.Name == "" {
		return fmt.Errorf("profile name is required")
	}
	profile.UpdatedAt = time.Now()
	if profile.CreatedAt.IsZero() {
		profile.CreatedAt = profile.UpdatedAt
	}
	if r.store != nil {
		return r.store.SaveEnvProfile(profile.ID, profile)
	}
	return nil
}

// ListEnvProfiles returns all saved environment profiles.
func (r *Runner) ListEnvProfiles() []*EnvProfile {
	if r.store == nil {
		return nil
	}
	ids, err := r.store.ListEnvProfiles()
	if err != nil {
		log.Printf("workflow: failed to list env profiles: %v", err)
		return nil
	}
	var profiles []*EnvProfile
	for _, id := range ids {
		var p EnvProfile
		if err := r.store.LoadEnvProfile(id, &p); err != nil {
			continue
		}
		profiles = append(profiles, &p)
	}
	return profiles
}

// GetEnvProfile loads a single env profile by ID.
func (r *Runner) GetEnvProfile(id string) (*EnvProfile, error) {
	if r.store == nil {
		return nil, fmt.Errorf("no store configured")
	}
	var p EnvProfile
	if err := r.store.LoadEnvProfile(id, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// DeleteEnvProfile removes an environment profile.
func (r *Runner) DeleteEnvProfile(id string) error {
	if r.store == nil {
		return fmt.Errorf("no store configured")
	}
	return r.store.DeleteEnvProfile(id)
}

// ---- Step Palette ----

// GetStepPalette returns all available step blocks for the visual builder.
func GetStepPalette() []StepBlock {
	return []StepBlock{
		{Type: "http_request", Label: "HTTP Request", Icon: "🌐", Agent: "APIProbe", TaskType: "http_request", Category: "http",
			Description: "Send GET/POST/PUT/DELETE request to an API endpoint",
			ParamDefs: map[string]string{"url": "https://api.example.com/endpoint", "method": "GET", "body": "{}", "headers": "{}"},
			Color: "#3b82f6"},
		{Type: "http_test", Label: "API Test", Icon: "🧪", Agent: "TestRunner", TaskType: "http_test", Category: "http",
			Description: "HTTP test with response validation and AI analysis",
			ParamDefs: map[string]string{"url": "https://api.example.com", "method": "GET", "expect_status": "200", "expect_contains": ""},
			Color: "#6366f1"},
		{Type: "page_load", Label: "Open Page", Icon: "🖥", Agent: "UITester", TaskType: "ui_test", Category: "ui",
			Description: "Load a web page and verify title/content",
			ParamDefs: map[string]string{"url": "https://app.example.com", "expect_title": "", "expect_content": ""},
			Color: "#06b6d4"},
		{Type: "element_check", Label: "Check Element", Icon: "🔍", Agent: "UITester", TaskType: "ui_test", Category: "ui",
			Description: "Verify specific elements exist on a page",
			ParamDefs: map[string]string{"url": "https://app.example.com", "search_text": "nav,footer,Login"},
			Color: "#06b6d4"},
		{Type: "screenshot", Label: "Screenshot", Icon: "📸", Agent: "UITester", TaskType: "ui_test", Category: "ui",
			Description: "Capture a screenshot of a web page",
			ParamDefs: map[string]string{"url": "https://app.example.com"},
			Color: "#06b6d4"},
		{Type: "playwright_test", Label: "Playwright Script", Icon: "🎭", Agent: "UITester", TaskType: "ui_test", Category: "ui",
			Description: "Run a custom Playwright browser automation script",
			ParamDefs: map[string]string{"url": "https://app.example.com", "script": "// Playwright script here"},
			Color: "#8b5cf6"},
		{Type: "accessibility_check", Label: "Accessibility", Icon: "♿", Agent: "UITester", TaskType: "ui_test", Category: "ui",
			Description: "Run accessibility audit on a page",
			ParamDefs: map[string]string{"url": "https://app.example.com"},
			Color: "#06b6d4"},
		{Type: "sql_query", Label: "SQL Query", Icon: "🗄", Agent: "DataTrace", TaskType: "sql_query", Category: "db",
			Description: "Execute a SQL query and capture results",
			ParamDefs: map[string]string{"connection_ref": "", "query": "SELECT 1"},
			Color: "#f59e0b"},
		{Type: "pod_status", Label: "Pod Status", Icon: "☸", Agent: "OpsGuard", TaskType: "pod_status", Category: "k8s",
			Description: "Check Kubernetes pod health and status",
			ParamDefs: map[string]string{"namespace": "default"},
			Color: "#22c55e"},
		{Type: "k8s_logs", Label: "Pod Logs", Icon: "📋", Agent: "OpsGuard", TaskType: "k8s_logs", Category: "k8s",
			Description: "Fetch and analyze Kubernetes pod logs",
			ParamDefs: map[string]string{"namespace": "default", "pod": "", "tail_lines": "200"},
			Color: "#22c55e"},
		{Type: "deployment_health", Label: "Deployments", Icon: "🚀", Agent: "OpsGuard", TaskType: "deployment_health", Category: "k8s",
			Description: "Check Kubernetes deployment status and replicas",
			ParamDefs: map[string]string{"namespace": "default"},
			Color: "#22c55e"},
		{Type: "k8s_events", Label: "K8s Events", Icon: "📡", Agent: "OpsGuard", TaskType: "event_watch", Category: "k8s",
			Description: "Watch Kubernetes cluster events for warnings/errors",
			ParamDefs: map[string]string{"namespace": "default"},
			Color: "#22c55e"},
		{Type: "health_check", Label: "Health Check", Icon: "💓", Agent: "EnvManager", TaskType: "health_check", Category: "http",
			Description: "Quick health check on a target URL or service",
			ParamDefs: map[string]string{"target": "https://app.example.com"},
			Color: "#10b981"},
		{Type: "security_scan", Label: "Security Scan", Icon: "🔒", Agent: "SecurityScanner", TaskType: "check_secrets", Category: "security",
			Description: "Scan for exposed secrets, credentials, and security issues",
			ParamDefs: map[string]string{"url": "https://app.example.com"},
			Color: "#ef4444"},
		{Type: "security_headers", Label: "Security Headers", Icon: "🛡", Agent: "SecurityScanner", TaskType: "check_csp", Category: "security",
			Description: "Check Content-Security-Policy and security headers",
			ParamDefs: map[string]string{"url": "https://app.example.com"},
			Color: "#ef4444"},
		{Type: "prometheus_query", Label: "Metrics Query", Icon: "📊", Agent: "MetricsCollector", TaskType: "prometheus_query", Category: "k8s",
			Description: "Run a Prometheus/metrics query",
			ParamDefs: map[string]string{"query": "up"},
			Color: "#f97316"},
		{Type: "create_issue", Label: "Create Issue", Icon: "🎫", Agent: "TaskMaster", TaskType: "create_issue", Category: "integration",
			Description: "Create a Jira or GitHub issue (often used for failure reporting)",
			ParamDefs: map[string]string{"platform": "github", "title": "", "labels": "automated"},
			Color: "#a855f7"},

		// ── Git / Diff Analysis ──
		{Type: "git_diff", Label: "Git Diff", Icon: "📝", Agent: "DiffAnalyzer", TaskType: "git_diff", Category: "git",
			Description: "Analyze git diff between branches, commits, or tags",
			ParamDefs: map[string]string{"repo_path": "", "from_ref": "main", "to_ref": "HEAD"},
			Color: "#f472b6"},
		{Type: "commit_log", Label: "Commit Log", Icon: "📜", Agent: "DiffAnalyzer", TaskType: "commit_log", Category: "git",
			Description: "Fetch recent commit history for a repo",
			ParamDefs: map[string]string{"repo_path": "", "branch": "main", "limit": "20"},
			Color: "#f472b6"},
		{Type: "git_blame", Label: "Git Blame", Icon: "🔎", Agent: "DiffAnalyzer", TaskType: "blame", Category: "git",
			Description: "Run git blame on a file to find who changed what",
			ParamDefs: map[string]string{"repo_path": "", "file_path": ""},
			Color: "#f472b6"},

		// ── Notifications ──
		{Type: "slack_notify", Label: "Slack Notify", Icon: "💬", Agent: "NotifyAgent", TaskType: "slack_notify", Category: "notify",
			Description: "Send a notification message to a Slack channel",
			ParamDefs: map[string]string{"channel": "#alerts", "message": "", "webhook_url": ""},
			Color: "#e879f9"},
		{Type: "teams_notify", Label: "Teams Notify", Icon: "📢", Agent: "NotifyAgent", TaskType: "teams_notify", Category: "notify",
			Description: "Send a notification to Microsoft Teams",
			ParamDefs: map[string]string{"message": "", "webhook_url": ""},
			Color: "#e879f9"},
		{Type: "webhook_notify", Label: "Webhook", Icon: "🔔", Agent: "NotifyAgent", TaskType: "webhook_notify", Category: "notify",
			Description: "Send a POST payload to any webhook URL",
			ParamDefs: map[string]string{"url": "", "payload": "{}"},
			Color: "#e879f9"},

		// ── Performance Testing ──
		{Type: "load_test", Label: "Load Test", Icon: "⚡", Agent: "PerformanceProfiler", TaskType: "load_test", Category: "perf",
			Description: "Run a load test with concurrent requests against a URL",
			ParamDefs: map[string]string{"url": "https://api.example.com", "concurrency": "10", "requests": "100", "method": "GET"},
			Color: "#fb923c"},
		{Type: "latency_profile", Label: "Latency Profile", Icon: "⏱", Agent: "PerformanceProfiler", TaskType: "latency_profile", Category: "perf",
			Description: "Profile response latency percentiles (p50/p95/p99)",
			ParamDefs: map[string]string{"url": "https://api.example.com", "requests": "50"},
			Color: "#fb923c"},

		// ── Discovery ──
		{Type: "ui_crawl", Label: "UI Crawl", Icon: "🕸", Agent: "UIDiscovery", TaskType: "ui_crawl", Category: "discovery",
			Description: "Crawl a web app to discover pages, links, and interactive elements",
			ParamDefs: map[string]string{"url": "https://app.example.com", "max_depth": "3"},
			Color: "#2dd4bf"},
		{Type: "generate_ui_tests", Label: "Generate UI Tests", Icon: "🤖", Agent: "UIDiscovery", TaskType: "generate_ui_tests", Category: "discovery",
			Description: "Auto-generate test cases from a UI discovery crawl",
			ParamDefs: map[string]string{"url": "https://app.example.com"},
			Color: "#2dd4bf"},
		{Type: "api_discover", Label: "API Discover", Icon: "🔬", Agent: "APIDiscovery", TaskType: "api_discover", Category: "discovery",
			Description: "Discover API endpoints from Swagger/OpenAPI spec",
			ParamDefs: map[string]string{"spec_url": "https://api.example.com/swagger.json"},
			Color: "#2dd4bf"},
		{Type: "generate_api_tests", Label: "Generate API Tests", Icon: "🤖", Agent: "APIDiscovery", TaskType: "generate_api_tests", Category: "discovery",
			Description: "Auto-generate test cases from an OpenAPI spec",
			ParamDefs: map[string]string{"spec_url": "https://api.example.com/swagger.json"},
			Color: "#2dd4bf"},

		// ── MFA ──
		{Type: "mfa_login", Label: "MFA Login", Icon: "🔐", Agent: "UITester", TaskType: "mfa_login", Category: "test",
			Description: "Launch headed browser for interactive MFA login — saves session for reuse",
			ParamDefs: map[string]string{"mfa_login_url": "https://login.example.com", "mfa_type": "totp", "mfa_timeout_sec": "120"},
			Color: "#a78bfa"},
	}
}

// GetSkillPaletteBlocks converts saved skills into StepBlock entries for the visual builder.
func GetSkillPaletteBlocks(registry *skills.Registry) []StepBlock {
	if registry == nil {
		return nil
	}
	allSkills := registry.List()
	blocks := make([]StepBlock, 0, len(allSkills))
	for _, s := range allSkills {
		taskType, _ := s.Config["task_type"].(string)
		if taskType == "" {
			taskType = "skill_exec"
		}
		paramDefs := make(map[string]string, len(s.Inputs))
		for _, inp := range s.Inputs {
			paramDefs[inp.Name] = "" // empty placeholder
		}
		blocks = append(blocks, StepBlock{
			Type:        "skill_" + s.ID,
			Label:       s.Name,
			Icon:        "⊕",
			Agent:       s.AgentName,
			TaskType:    taskType,
			Category:    "skill",
			Description: s.Description,
			ParamDefs:   paramDefs,
			Color:       "#14b8a6",
		})
	}
	return blocks
}
