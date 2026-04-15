package agents

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// SkillBuilder is a meta-agent that creates reusable skills from investigation patterns.
type SkillBuilder struct {
	BaseAgent
}

// NewSkillBuilder creates a SkillBuilder agent.
func NewSkillBuilder(eventBus *core.EventBus, deps *Deps) *SkillBuilder {
	return &SkillBuilder{
		BaseAgent: NewBaseAgent(
			"SkillBuilder",
			"Meta-agent that creates reusable skills from patterns using LLM",
			[]string{"analyze_pattern", "generate_skill", "validate_skill"},
			eventBus,
			deps,
		),
	}
}

func (s *SkillBuilder) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	s.setStatus(core.AgentStatusRunning)
	defer s.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	patternData, _ := job.Params["pattern"].(string)
	agentName, _ := job.Params["agent_name"].(string)

	if action == "" {
		action = "generate_skill"
	}

	s.emitProgress(ctx, 0.1, fmt.Sprintf("SkillBuilder: %s", action))

	if s.deps.LLM == nil || !s.deps.LLM.Available() {
		return nil, fmt.Errorf("SkillBuilder requires LLM — configure API key in Settings > LLM/AI")
	}

	s.emitProgress(ctx, 0.3, "Analyzing patterns with AI")

	prompt := fmt.Sprintf(`Analyze this investigation pattern and generate a reusable skill definition.
The skill should be a JSON object with these fields:
- name: short snake_case name
- description: what the skill does
- agent_name: which agent should execute it (one of: TestRunner, OpsGuard, DataTrace, APIProbe, SecurityScanner, MetricsCollector, EnvManager, TaskMaster)
- inputs: array of {name, type, required, description}
- config: any default configuration

Pattern data: %s
%s`, patternData, func() string {
		if agentName != "" {
			return fmt.Sprintf("Target agent: %s", agentName)
		}
		return ""
	}())

	llmResp, err := s.deps.LLM.Complete(ctx,
		"You are a DevOps automation expert. Generate reusable skill definitions as JSON. Return ONLY valid JSON, no markdown.",
		prompt,
	)
	if err != nil {
		return nil, fmt.Errorf("LLM skill generation failed: %w", err)
	}

	s.emitProgress(ctx, 0.7, "Parsing generated skill")

	// Try to parse the LLM response as JSON
	var skillDef map[string]interface{}
	if err := json.Unmarshal([]byte(llmResp.Content), &skillDef); err != nil {
		// Return raw response if not valid JSON
		return &core.Result{
			ID:     uuid.New().String(),
			Status: core.AgentStatusSuccess,
			Data: map[string]interface{}{
				"raw_response": llmResp.Content,
				"parse_error":  err.Error(),
				"message":      "LLM response was not valid JSON — review and adjust manually",
			},
		}, nil
	}

	s.emitProgress(ctx, 1.0, "Skill generation complete")

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"skill":      skillDef,
			"skill_json": llmResp.Content,
			"tokens":     llmResp.TokensUsed,
		},
	}, nil
}
