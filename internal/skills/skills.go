package skills

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/store"
)

// Registry manages the collection of available skills.
type Registry struct {
	mu     sync.RWMutex
	skills map[string]*core.Skill
	store  *store.Store // optional – nil means in-memory only
}

// NewRegistry creates a new skill registry.
func NewRegistry() *Registry {
	return &Registry{
		skills: make(map[string]*core.Skill),
	}
}

// SetStore attaches a persistent store and loads saved skills from disk.
func (r *Registry) SetStore(s *store.Store) {
	r.store = s
	r.loadFromDisk()
}

// loadFromDisk loads all persisted skill JSON files into the in-memory map.
func (r *Registry) loadFromDisk() {
	if r.store == nil {
		return
	}
	ids, err := r.store.ListSkills()
	if err != nil {
		log.Printf("skills: failed to list stored skills: %v", err)
		return
	}
	for _, id := range ids {
		var skill core.Skill
		if err := r.store.LoadSkill(id, &skill); err != nil {
			log.Printf("skills: failed to load skill %s: %v", id, err)
			continue
		}
		r.mu.Lock()
		r.skills[skill.ID] = &skill
		r.mu.Unlock()
		log.Printf("skills: loaded persisted skill %s (%s)", skill.ID, skill.Name)
	}
}

// Register adds a skill to the registry and persists it to disk.
func (r *Registry) Register(skill *core.Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.skills[skill.ID]; exists {
		return fmt.Errorf("skill %q already registered", skill.ID)
	}

	r.skills[skill.ID] = skill

	// Persist to disk
	if r.store != nil {
		if err := r.store.SaveSkill(skill.ID, skill); err != nil {
			log.Printf("skills: failed to persist skill %s: %v", skill.ID, err)
		}
	}

	return nil
}

// Get retrieves a skill by ID.
func (r *Registry) Get(id string) (*core.Skill, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.skills[id]
	return s, ok
}

// List returns all registered skills.
func (r *Registry) List() []*core.Skill {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]*core.Skill, 0, len(r.skills))
	for _, s := range r.skills {
		result = append(result, s)
	}
	return result
}

// ListForAgent returns skills available for a specific agent.
func (r *Registry) ListForAgent(agentName string) []*core.Skill {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []*core.Skill
	for _, s := range r.skills {
		if s.AgentName == agentName {
			result = append(result, s)
		}
	}
	return result
}

// Remove deletes a skill from the registry and disk.
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.skills[id]; !exists {
		return fmt.Errorf("skill %q not found", id)
	}

	delete(r.skills, id)

	// Remove from disk
	if r.store != nil {
		if err := r.store.DeleteSkill(id); err != nil {
			log.Printf("skills: failed to delete skill %s from disk: %v", id, err)
		}
	}

	return nil
}

// Update replaces a skill and persists the change.
func (r *Registry) Update(skill *core.Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.skills[skill.ID] = skill

	if r.store != nil {
		if err := r.store.SaveSkill(skill.ID, skill); err != nil {
			log.Printf("skills: failed to persist updated skill %s: %v", skill.ID, err)
		}
	}
	return nil
}

// Executor runs skills with resolved inputs.
type Executor struct {
	registry       *Registry
	secretResolver *SecretResolver
	eventBus       *core.EventBus
}

// NewExecutor creates a skill executor.
func NewExecutor(registry *Registry, secretResolver *SecretResolver, eventBus *core.EventBus) *Executor {
	return &Executor{
		registry:       registry,
		secretResolver: secretResolver,
		eventBus:       eventBus,
	}
}

// Execute runs a skill, resolving secret references from the vault.
func (e *Executor) Execute(ctx context.Context, skillID string, inputs map[string]interface{}) (map[string]interface{}, error) {
	skill, ok := e.registry.Get(skillID)
	if !ok {
		return nil, fmt.Errorf("skill %q not found", skillID)
	}

	// Resolve secret references
	resolved := make(map[string]interface{}, len(inputs))
	for _, input := range skill.Inputs {
		val, hasVal := inputs[input.Name]

		if input.Type == "secret" && input.Ref != "" {
			secretVal, err := e.secretResolver.Resolve(input.Ref, skill.AgentName)
			if err != nil {
				return nil, fmt.Errorf("resolve secret %q: %w", input.Ref, err)
			}
			resolved[input.Name] = string(secretVal)
			continue
		}

		if input.Required && !hasVal {
			return nil, fmt.Errorf("required input %q not provided", input.Name)
		}

		if hasVal {
			resolved[input.Name] = val
		}
	}

	if e.eventBus != nil {
		e.eventBus.Publish(&core.Event{
			Type:   core.EventSkillExecuted,
			Source: skill.AgentName,
			Data: map[string]interface{}{
				"skill_id":   skill.ID,
				"skill_name": skill.Name,
			},
		})
	}

	return resolved, nil
}

// Validator checks skill definitions for correctness.
type Validator struct{}

// NewValidator creates a skill validator.
func NewValidator() *Validator {
	return &Validator{}
}

// Validate checks a skill definition.
func (v *Validator) Validate(skill *core.Skill) []string {
	var errors []string

	if skill.ID == "" {
		errors = append(errors, "skill ID is required")
	}
	if skill.Name == "" {
		errors = append(errors, "skill name is required")
	}
	if skill.AgentName == "" {
		errors = append(errors, "skill agent_name is required")
	}

	for _, input := range skill.Inputs {
		if input.Name == "" {
			errors = append(errors, "input name is required")
		}
		if input.Type == "" {
			errors = append(errors, fmt.Sprintf("input %q type is required", input.Name))
		}
	}

	return errors
}
