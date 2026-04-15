package chat

import "time"

// Mode controls how the chat processes a message.
type Mode string

const (
	ModeAsk  Mode = "ask"  // Quick single-shot answer
	ModePlan Mode = "plan" // Deep research: plan → execute → summarise
	ModeAct  Mode = "act"  // ReAct agent loop: think → act → observe → repeat
)

// Skill identifies which capabilities are active for a session.
type Skill string

const (
	SkillKubernetes Skill = "kubernetes"
	SkillDatabase   Skill = "database"
	SkillGitHub     Skill = "github"
	SkillJira       Skill = "jira"
	SkillConfluence Skill = "confluence"
	SkillAPI        Skill = "api"
	SkillSecurity   Skill = "security"
	SkillMetrics    Skill = "metrics"
	SkillGeneral    Skill = "general"
)

// Attachment is a file or image attached to a message.
type Attachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
}

// SkillInfo describes a skill for the frontend.
type SkillInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// AllSkills returns every known skill.
func AllSkills() []Skill {
	return []Skill{
		SkillKubernetes, SkillDatabase, SkillGitHub,
		SkillJira, SkillConfluence, SkillAPI,
		SkillSecurity, SkillMetrics, SkillGeneral,
	}
}

// AllSkillInfos returns labelled info for every skill.
func AllSkillInfos() []SkillInfo {
	return []SkillInfo{
		{ID: "kubernetes", Label: "Kubernetes", Description: "Query pods, deployments, services, namespaces"},
		{ID: "database", Label: "Database", Description: "Inspect configured database connections"},
		{ID: "github", Label: "GitHub", Description: "PRs, commits, repo info"},
		{ID: "jira", Label: "Jira", Description: "Search and browse Jira issues"},
		{ID: "confluence", Label: "Confluence", Description: "Search Confluence pages and spaces"},
		{ID: "api", Label: "API", Description: "Test and probe API endpoints"},
		{ID: "security", Label: "Security", Description: "Security analysis and scanning"},
		{ID: "metrics", Label: "Metrics", Description: "Prometheus metrics and alerting"},
		{ID: "general", Label: "General", Description: "General-purpose LLM reasoning"},
	}
}

// Message is one turn in the conversation.
type Message struct {
	ID          string                 `json:"id"`
	Role        string                 `json:"role"` // "user", "assistant", "system", "plan"
	Content     string                 `json:"content"`
	Mode        Mode                   `json:"mode,omitempty"`
	Skills      []Skill                `json:"skills,omitempty"`       // skills used for this reply
	Attachments []Attachment           `json:"attachments,omitempty"` // file/image attachments
	Metadata    map[string]interface{} `json:"metadata,omitempty"`     // latency, tokens, agent, step info
	Timestamp   time.Time              `json:"timestamp"`
}

// PlanStep is one step in a deep-research plan.
type PlanStep struct {
	Index       int    `json:"index"`
	Description string `json:"description"`
	Skill       Skill  `json:"skill"`
	Query       string `json:"query"`
	Status      string `json:"status"` // "pending", "running", "done", "failed"
	Result      string `json:"result,omitempty"`
}

// ThoughtStep captures one iteration of the ReAct (Reasoning + Acting) loop.
type ThoughtStep struct {
	Index       int    `json:"index"`
	Thought     string `json:"thought"`
	Action      string `json:"action,omitempty"`       // tool name
	ActionInput string `json:"action_input,omitempty"` // JSON args
	Observation string `json:"observation,omitempty"`  // tool result
	IsFinal     bool   `json:"is_final"`
}

// Session holds the state of one chat conversation.
type Session struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	ActiveSkills  []Skill           `json:"active_skills"`
	Messages      []Message         `json:"messages"`
	Context       map[string]string `json:"context,omitempty"` // resource overrides: k8s_namespace, db_connection, etc.
	TokenUsage    TokenUsage        `json:"token_usage"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// TokenUsage tracks cumulative LLM token consumption for a session.
type TokenUsage struct {
	TotalTokens    int `json:"total_tokens"`
	MessageCount   int `json:"message_count"`   // number of LLM calls
}
