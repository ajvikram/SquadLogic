package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// TaskMaster manages Jira/GitHub issue reporting and tracking.
type TaskMaster struct {
	BaseAgent
}

// NewTaskMaster creates a TaskMaster agent.
func NewTaskMaster(eventBus *core.EventBus, deps *Deps) *TaskMaster {
	return &TaskMaster{
		BaseAgent: NewBaseAgent(
			"TaskMaster",
			"Creates and manages Jira/GitHub issues from investigation results",
			[]string{"create_issue", "update_issue", "link_artifacts", "comment"},
			eventBus,
			deps,
		),
	}
}

func (t *TaskMaster) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	t.setStatus(core.AgentStatusRunning)
	defer t.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	platform, _ := job.Params["platform"].(string)
	title, _ := job.Params["title"].(string)
	description, _ := job.Params["description"].(string)
	labels, _ := job.Params["labels"].(string)

	if action == "" {
		action = "create_issue"
	}
	if platform == "" {
		platform = "github"
	}

	t.emitProgress(ctx, 0.1, fmt.Sprintf("TaskMaster: %s on %s", action, platform))

	// Auto-generate description with LLM if not provided
	if description == "" && t.deps.LLM != nil && t.deps.LLM.Available() {
		t.emitProgress(ctx, 0.2, "Generating issue description with AI")
		summaryData, _ := json.Marshal(job.Params)
		llmResp, err := t.deps.LLM.Complete(ctx,
			"You are a QA engineer. Generate a concise bug report description from this investigation data. Include steps to reproduce if applicable.",
			string(summaryData),
		)
		if err == nil {
			description = llmResp.Content
		}
	}

	data := map[string]interface{}{
		"action":   action,
		"platform": platform,
	}

	switch platform {
	case "github":
		result, err := t.githubAction(ctx, action, title, description, labels)
		if err != nil {
			return nil, err
		}
		for k, v := range result {
			data[k] = v
		}

	case "jira":
		result, err := t.jiraAction(ctx, action, title, description)
		if err != nil {
			return nil, err
		}
		for k, v := range result {
			data[k] = v
		}

	default:
		return nil, fmt.Errorf("unknown platform: %s (supported: github, jira)", platform)
	}

	t.emitProgress(ctx, 1.0, "Task management complete")

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}

func (t *TaskMaster) githubAction(ctx context.Context, action, title, description, labels string) (map[string]interface{}, error) {
	cfg := t.deps.Config
	ghConfigs := cfg.AllGitHubConfigs()
	if len(ghConfigs) == 0 {
		return nil, fmt.Errorf("GitHub not configured — set repo and PAT in Settings > Integrations")
	}
	ghCfg := ghConfigs[0] // use first instance for task creation

	apiURL := ghCfg.APIURL
	if apiURL == "" {
		apiURL = "https://api.github.com"
	}

	// Resolve PAT from vault
	pat := ""
	if ghCfg.PATRef != "" && t.deps.CredStore != nil {
		val, err := t.deps.CredStore.Get(ghCfg.PATRef, "task_master")
		if err == nil {
			pat = string(val)
		}
	}
	if pat == "" {
		return nil, fmt.Errorf("GitHub PAT not found — store it in Credentials as '%s'", ghCfg.PATRef)
	}

	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	switch action {
	case "create_issue":
		if title == "" {
			return nil, fmt.Errorf("create_issue requires 'title' parameter")
		}
		t.emitProgress(ctx, 0.5, fmt.Sprintf("Creating issue: %s", title))

		issueBody := map[string]interface{}{
			"title": title,
			"body":  description,
		}
		if labels != "" {
			issueBody["labels"] = []string{labels}
		}
		jsonBody, _ := json.Marshal(issueBody)

		url := fmt.Sprintf("%s/repos/%s/issues", apiURL, ghCfg.Repo)
		req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
		req.Header.Set("Authorization", "token "+pat)
		req.Header.Set("Accept", "application/vnd.github.v3+json")
		req.Header.Set("Content-Type", "application/json")

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("github request: %w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)

		if resp.StatusCode != 201 {
			return nil, fmt.Errorf("github create issue failed (%d): %s", resp.StatusCode, string(body))
		}

		var issue map[string]interface{}
		json.Unmarshal(body, &issue)
		return map[string]interface{}{
			"issue_url":    issue["html_url"],
			"issue_number": issue["number"],
			"issue_id":     fmt.Sprintf("#%v", issue["number"]),
		}, nil

	default:
		return map[string]interface{}{"message": "action not yet implemented"}, nil
	}
}

func (t *TaskMaster) jiraAction(ctx context.Context, action, title, description string) (map[string]interface{}, error) {
	cfg := t.deps.Config
	jiraConfigs := cfg.AllJiraConfigs()
	if len(jiraConfigs) == 0 {
		return nil, fmt.Errorf("Jira not configured — set URL and API key in Settings > Integrations")
	}
	jCfg := jiraConfigs[0] // use first instance for task creation

	apiKey := ""
	if jCfg.APIKeyRef != "" && t.deps.CredStore != nil {
		val, err := t.deps.CredStore.Get(jCfg.APIKeyRef, "task_master")
		if err == nil {
			apiKey = string(val)
		}
	}
	if apiKey == "" {
		return nil, fmt.Errorf("Jira API key not found — store it in Credentials as '%s'", jCfg.APIKeyRef)
	}

	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	switch action {
	case "create_issue":
		if title == "" {
			return nil, fmt.Errorf("create_issue requires 'title' parameter")
		}
		t.emitProgress(ctx, 0.5, fmt.Sprintf("Creating Jira issue: %s", title))

		issueData := map[string]interface{}{
			"fields": map[string]interface{}{
				"project":     map[string]string{"key": jCfg.ProjectKey},
				"summary":     title,
				"description": description,
				"issuetype":   map[string]string{"name": "Bug"},
			},
		}
		jsonBody, _ := json.Marshal(issueData)

		url := fmt.Sprintf("%s/rest/api/2/issue", jCfg.URL)
		req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth(jCfg.Username, apiKey)

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("jira request: %w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)

		if resp.StatusCode != 201 {
			return nil, fmt.Errorf("jira create issue failed (%d): %s", resp.StatusCode, string(body))
		}

		var issue map[string]interface{}
		json.Unmarshal(body, &issue)
		return map[string]interface{}{
			"issue_key": issue["key"],
			"issue_url": fmt.Sprintf("%s/browse/%s", jCfg.URL, issue["key"]),
			"issue_id":  issue["key"],
		}, nil

	default:
		return map[string]interface{}{"message": "action not yet implemented"}, nil
	}
}
