package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/confluence"
	"github.com/squadlogic/squadlogic/internal/gitclient"
	"github.com/squadlogic/squadlogic/internal/jira"
	"github.com/squadlogic/squadlogic/internal/kubectl"
	"github.com/squadlogic/squadlogic/internal/llm"
	"github.com/squadlogic/squadlogic/internal/media"
	"github.com/squadlogic/squadlogic/internal/security"
)

// Orchestrator routes chat messages to skills and the LLM.
type Orchestrator struct {
	llm        *llm.Client
	cfg        *config.Config
	kubectl    *kubectl.Runner
	k8sMap     map[string]*kubectl.Runner // multi-cluster: name → Runner
	jiraMap    map[string]*jira.Client
	confluMap  map[string]*confluence.Client
	githubMap  map[string]*gitclient.Client
	credStore  *security.CredentialStore
	manager    *Manager
	emitFn     func(eventName string, data ...interface{})
	dbQueryFn  func(connName, query string) ([]map[string]interface{}, error) // executes a read-only query
	dbSchemaFn func(connName string) ([]map[string]interface{}, error)        // returns schema info
	mediaCl    *media.Client // multimodal AI (STT, TTS, image, video)

	// Discovery cache — loaded once, refreshed periodically
	cacheMu    sync.RWMutex
	cachedCtx  string                 // pre-built discovery context string
	cachedSumm map[string]interface{} // resource summary for welcome screen
	cacheTime  time.Time
	cacheTTL   time.Duration
}

// OrchestratorDeps bundles dependencies.
type OrchestratorDeps struct {
	LLM        *llm.Client
	Config     *config.Config
	Kubectl    *kubectl.Runner
	K8sMap     map[string]*kubectl.Runner
	JiraMap    map[string]*jira.Client
	ConfluMap  map[string]*confluence.Client
	GitHubMap  map[string]*gitclient.Client
	CredStore  *security.CredentialStore
	Manager    *Manager
	EmitFn     func(eventName string, data ...interface{})
	DBQueryFn  func(connName, query string) ([]map[string]interface{}, error)
	DBSchemaFn func(connName string) ([]map[string]interface{}, error)
	Media      *media.Client
}

// NewOrchestrator creates an Orchestrator.
func NewOrchestrator(d OrchestratorDeps) *Orchestrator {
	return &Orchestrator{
		llm:        d.LLM,
		cfg:        d.Config,
		kubectl:    d.Kubectl,
		k8sMap:     d.K8sMap,
		jiraMap:    d.JiraMap,
		confluMap:  d.ConfluMap,
		githubMap:  d.GitHubMap,
		credStore:  d.CredStore,
		manager:    d.Manager,
		emitFn:     d.EmitFn,
		dbQueryFn:  d.DBQueryFn,
		dbSchemaFn: d.DBSchemaFn,
		mediaCl:    d.Media,
		cacheTTL:   5 * time.Minute,
	}
}

// emit sends a progress event to the frontend if emitFn is set.
func (o *Orchestrator) emit(step string) {
	if o.emitFn != nil {
		o.emitFn("chat:thinking", map[string]string{"step": step})
	}
}

// emitStream sends a streaming content chunk to the frontend.
func (o *Orchestrator) emitStream(sessionID, content string) {
	if o.emitFn != nil {
		o.emitFn("chat:stream", map[string]string{
			"session_id": sessionID,
			"content":    content,
		})
	}
}

// SetGitHubMap replaces the GitHub client map (called after config update).
func (o *Orchestrator) SetGitHubMap(m map[string]*gitclient.Client) {
	o.githubMap = m
	o.InvalidateCache()
}

// SetK8sMap replaces the K8s runners map (called after config update).
func (o *Orchestrator) SetK8sMap(m map[string]*kubectl.Runner) {
	o.k8sMap = m
	o.InvalidateCache()
}

// SetJiraMap replaces the Jira client map (called after config update).
func (o *Orchestrator) SetJiraMap(m map[string]*jira.Client) {
	o.jiraMap = m
	o.InvalidateCache()
}

// SetConfluenceMap replaces the Confluence client map (called after config update).
func (o *Orchestrator) SetConfluenceMap(m map[string]*confluence.Client) {
	o.confluMap = m
	o.InvalidateCache()
}

// SetMediaClient replaces the media client (called after media config update).
func (o *Orchestrator) SetMediaClient(c *media.Client) {
	o.mediaCl = c
}

// SwapLLM replaces the orchestrator's LLM client and returns the previous one.
// The caller is responsible for restoring the previous client after the request.
func (o *Orchestrator) SwapLLM(c *llm.Client) *llm.Client {
	prev := o.llm
	o.llm = c
	return prev
}

// InvalidateCache forces re-fetching discovery context on next message.
func (o *Orchestrator) InvalidateCache() {
	o.cacheMu.Lock()
	defer o.cacheMu.Unlock()
	o.cacheTime = time.Time{}
	o.cachedCtx = ""
	o.cachedSumm = nil
}

// GetResourceSummary returns a summary of all available resources for the welcome screen.
func (o *Orchestrator) GetResourceSummary() map[string]interface{} {
	o.ensureCache()
	o.cacheMu.RLock()
	defer o.cacheMu.RUnlock()
	if o.cachedSumm != nil {
		return o.cachedSumm
	}
	return map[string]interface{}{}
}

// ensureCache rebuilds the discovery cache if expired.
func (o *Orchestrator) ensureCache() {
	o.cacheMu.RLock()
	if !o.cacheTime.IsZero() && time.Since(o.cacheTime) < o.cacheTTL {
		o.cacheMu.RUnlock()
		return
	}
	o.cacheMu.RUnlock()

	o.cacheMu.Lock()
	defer o.cacheMu.Unlock()

	// Double-check after acquiring write lock
	if !o.cacheTime.IsZero() && time.Since(o.cacheTime) < o.cacheTTL {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var parts []string
	summary := map[string]interface{}{}

	// Kubernetes
	if o.kubectl != nil {
		if ns, err := o.kubectl.GetNamespaces(ctx); err == nil && len(ns) > 0 {
			parts = append(parts, fmt.Sprintf("**K8s Namespaces** (%d): %s", len(ns), strings.Join(truncateList(ns, 15), ", ")))
			summary["kubernetes"] = map[string]interface{}{
				"available":  true,
				"namespaces": len(ns),
				"names":      truncateList(ns, 8),
			}
		}
	}

	// Jira (all instances)
	for name, jc := range o.jiraMap {
		if jc == nil {
			continue
		}
		if projects, err := jc.GetProjects(ctx); err == nil && len(projects) > 0 {
			names := make([]string, 0, len(projects))
			for _, p := range projects {
				names = append(names, p.Key+" ("+p.Name+")")
			}
			label := "Jira"
			if len(o.jiraMap) > 1 {
				label = "Jira [" + name + "]"
			}
			parts = append(parts, fmt.Sprintf("**%s Projects** (%d): %s", label, len(projects), strings.Join(truncateList(names, 10), ", ")))
			if summary["jira"] == nil {
				summary["jira"] = map[string]interface{}{
					"available": true,
					"instances": []map[string]interface{}{},
				}
			}
			jiraSumm := summary["jira"].(map[string]interface{})
			instances := jiraSumm["instances"].([]map[string]interface{})
			instances = append(instances, map[string]interface{}{
				"name":     name,
				"projects": len(projects),
				"names":    truncateList(names, 6),
			})
			jiraSumm["instances"] = instances
		}
	}

	// GitHub (all instances)
	for name, gc := range o.githubMap {
		if gc == nil || !gc.Available() {
			continue
		}
		repo := ""
		if o.cfg != nil {
			for _, ghCfg := range o.cfg.AllGitHubConfigs() {
				if ghCfg.Name == name {
					repo = ghCfg.Repo
					break
				}
			}
		}
		if repo == "" {
			continue
		}
		if info, err := gc.GetRepoInfo(ctx, repo); err == nil {
			label := "GitHub"
			if len(o.githubMap) > 1 {
				label = "GitHub [" + name + "]"
			}
			parts = append(parts, fmt.Sprintf("**%s Repo**: %s (%s) — %d open issues",
				label, repo, info.Language, info.OpenIssues))
			if summary["github"] == nil {
				summary["github"] = map[string]interface{}{
					"available": true,
					"instances": []map[string]interface{}{},
				}
			}
			ghSumm := summary["github"].(map[string]interface{})
			instances := ghSumm["instances"].([]map[string]interface{})
			instances = append(instances, map[string]interface{}{
				"name":        name,
				"repo":        repo,
				"language":    info.Language,
				"open_issues": info.OpenIssues,
			})
			ghSumm["instances"] = instances
		}
	}

	// Confluence (all instances)
	for name, cc := range o.confluMap {
		if cc == nil {
			continue
		}
		if spaces, err := cc.GetSpaces(ctx); err == nil && len(spaces) > 0 {
			names := make([]string, 0, len(spaces))
			for _, s := range spaces {
				names = append(names, s.Key)
			}
			label := "Confluence"
			if len(o.confluMap) > 1 {
				label = "Confluence [" + name + "]"
			}
			parts = append(parts, fmt.Sprintf("**%s Spaces** (%d): %s", label, len(spaces), strings.Join(truncateList(names, 10), ", ")))
			if summary["confluence"] == nil {
				summary["confluence"] = map[string]interface{}{
					"available": true,
					"instances": []map[string]interface{}{},
				}
			}
			confSumm := summary["confluence"].(map[string]interface{})
			instances := confSumm["instances"].([]map[string]interface{})
			instances = append(instances, map[string]interface{}{
				"name":   name,
				"spaces": len(spaces),
				"names":  truncateList(names, 6),
			})
			confSumm["instances"] = instances
		}
	}

	// Database
	if o.cfg != nil && len(o.cfg.Database.Connections) > 0 {
		var dbParts []string
		var dbNames []string
		for _, c := range o.cfg.Database.Connections {
			info := fmt.Sprintf("**DB %s** (%s, %s/%s)", c.Name, c.Driver, c.Host, c.Database)
			if o.dbSchemaFn != nil {
				if tables, err := o.dbSchemaFn(c.Name); err == nil && len(tables) > 0 {
					var tNames []string
					for _, t := range tables {
						if name, ok := t["table"].(string); ok {
							tNames = append(tNames, name)
						}
					}
					info += fmt.Sprintf(" — %d tables: %s", len(tNames), strings.Join(truncateList(tNames, 15), ", "))
				}
			}
			dbParts = append(dbParts, info)
			dbNames = append(dbNames, c.Name+" ("+c.Driver+")")
		}
		parts = append(parts, strings.Join(dbParts, "\n"))
		var connList []map[string]string
		for _, c := range o.cfg.Database.Connections {
			connList = append(connList, map[string]string{
				"name": c.Name, "driver": c.Driver, "host": c.Host, "database": c.Database,
			})
		}
		summary["database"] = map[string]interface{}{
			"available":       true,
			"connections":     len(o.cfg.Database.Connections),
			"names":           dbNames,
			"connection_list": connList,
		}
	}

	// Prometheus
	if o.cfg != nil && o.cfg.Prometheus.URL != "" {
		parts = append(parts, fmt.Sprintf("**Prometheus**: %s", o.cfg.Prometheus.URL))
		summary["metrics"] = map[string]interface{}{
			"available": true,
			"url":       o.cfg.Prometheus.URL,
		}
	}

	o.cachedCtx = strings.Join(parts, "\n")
	o.cachedSumm = summary
	o.cacheTime = time.Now()
}

// Ask handles a single-shot question using selected skills as context.
func (o *Orchestrator) Ask(ctx context.Context, sessionID, userMsg, model string, images []string) (*Message, error) {
	o.llm.SetModel(model)
	sess, err := o.manager.GetSession(sessionID)
	if err != nil {
		return nil, err
	}

	// Use cached discovery context (fast) + targeted live actions
	o.emit("Loading resource context…")
	o.ensureCache()
	o.cacheMu.RLock()
	baseCtx := o.cachedCtx
	o.cacheMu.RUnlock()

	// Execute live skill actions (DB queries, GitHub issues, etc.) when the user asks for data
	actionCtx := o.executeSkillActions(ctx, sess.ActiveSkills, baseCtx, userMsg, sess.Context)
	skillCtx := baseCtx
	if actionCtx != "" {
		skillCtx += "\n\n## Live Query Results\n" + actionCtx
	}

	// Layer 2: Reactive chain — if multiple skills are active and the query spans resources,
	// ask the LLM if follow-up data is needed, then fetch and append.
	if len(sess.ActiveSkills) > 1 && actionCtx != "" {
		followUp := o.reactiveFollowUp(ctx, sess.ActiveSkills, userMsg, actionCtx, sess.Context)
		if followUp != "" {
			skillCtx += "\n\n## Follow-up Data (cross-resource)\n" + followUp
		}
	}

	// Build conversation for LLM
	o.emit("Building conversation…")
	messages := o.buildLLMMessages(sess, skillCtx, userMsg, images)

	o.emit("Waiting for model response…")
	start := time.Now()

	// Try streaming first, fall back to non-streaming
	resp, err := o.llm.StreamChatComplete(ctx, messages, func(chunk string) {
		o.emitStream(sessionID, chunk)
	})
	if err != nil {
		// Fallback to non-streaming
		resp, err = o.llm.ChatComplete(ctx, messages)
		if err != nil {
			return nil, fmt.Errorf("LLM error: %w", err)
		}
	}

	// Signal stream done
	if o.emitFn != nil {
		o.emitFn("chat:stream:done", map[string]string{"session_id": sessionID})
	}
	o.emit("")

	// Strip <think>...</think> CoT blocks — emit them separately as thinking events
	// so models like DeepSeek-R1 / Qwen-thinking show clean final answers.
	cotThinking, cleanContent := stripCoT(resp.Content)
	if cotThinking != "" {
		o.emit("Chain of thought: " + truncateStr(cotThinking, 200))
	}
	if cleanContent == "" {
		cleanContent = resp.Content // fallback if stripping removed everything
	}

	reply := &Message{
		ID:      uuid.NewString(),
		Role:    "assistant",
		Content: cleanContent,
		Mode:    ModeAsk,
		Skills:  sess.ActiveSkills,
		Metadata: map[string]interface{}{
			"tokens":     resp.TokensUsed,
			"model":      resp.Model,
			"latency_ms": time.Since(start).Milliseconds(),
		},
		Timestamp: time.Now(),
	}
	return reply, nil
}

// Plan handles deep-research mode: generates a plan, executes steps, synthesises.
func (o *Orchestrator) Plan(ctx context.Context, sessionID, userMsg, model string) ([]*Message, error) {
	o.llm.SetModel(model)
	sess, err := o.manager.GetSession(sessionID)
	if err != nil {
		return nil, err
	}

	// Step 1 — generate research plan
	o.emit("Generating research plan…")
	planSteps, err := o.generatePlan(ctx, sess, userMsg)
	if err != nil {
		return nil, fmt.Errorf("planning failed: %w", err)
	}

	var msgs []*Message

	// Emit plan message
	planLines := make([]string, len(planSteps))
	for i, s := range planSteps {
		planLines[i] = fmt.Sprintf("%d. **[%s]** %s", i+1, s.Skill, s.Description)
	}
	planMsg := &Message{
		ID:        uuid.NewString(),
		Role:      "plan",
		Content:   "## Research Plan\n\n" + strings.Join(planLines, "\n"),
		Mode:      ModePlan,
		Timestamp: time.Now(),
	}
	msgs = append(msgs, planMsg)

	// Step 2 — execute each plan step with inter-step data passing
	stepResults := make([]string, 0, len(planSteps))
	stepContext := make(map[string]string) // key: "step_N_result" → value: result text
	for i := range planSteps {
		step := &planSteps[i]
		step.Status = "running"

		o.emit(fmt.Sprintf("Step %d/%d: %s [%s]…", i+1, len(planSteps), step.Description, step.Skill))

		// Enrich step query with prior step context when cross-referencing
		enrichedQuery := step.Query
		if i > 0 && len(stepContext) > 0 {
			enrichedQuery = o.enrichStepQuery(ctx, step, stepContext)
		}
		step.Query = enrichedQuery

		result := o.executeStep(ctx, step, sess.Context)
		step.Result = result
		step.Status = "done"
		stepContext[fmt.Sprintf("step_%d_result", i+1)] = truncateStr(result, 2000)
		stepContext[fmt.Sprintf("step_%d_skill", i+1)] = string(step.Skill)

		stepMsg := &Message{
			ID:      uuid.NewString(),
			Role:    "assistant",
			Content: fmt.Sprintf("### Step %d: %s\n\n%s", i+1, step.Description, result),
			Mode:    ModePlan,
			Skills:  []Skill{step.Skill},
			Metadata: map[string]interface{}{
				"step_index": i,
				"skill":      string(step.Skill),
			},
			Timestamp: time.Now(),
		}
		msgs = append(msgs, stepMsg)
		stepResults = append(stepResults, fmt.Sprintf("Step %d (%s): %s\n%s", i+1, step.Skill, step.Description, result))
	}

	// Step 3 — synthesise final answer
	o.emit("Synthesising final answer…")
	synthesised, err := o.synthesise(ctx, sess, userMsg, stepResults)
	if err != nil {
		synthesised = "I gathered the information above but couldn't produce a final summary. Please review the individual step results."
	}

	finalMsg := &Message{
		ID:        uuid.NewString(),
		Role:      "assistant",
		Content:   synthesised,
		Mode:      ModePlan,
		Skills:    sess.ActiveSkills,
		Metadata:  map[string]interface{}{"final": true},
		Timestamp: time.Now(),
	}
	msgs = append(msgs, finalMsg)

	o.emit("")
	return msgs, nil
}

// ---------- ReAct agent (ModeAct) ----------

const maxReactIter = 10

const reactSystemPrompt = `You are SquadLogic Agent — an autonomous engineering AI that can query live infrastructure and generate media.

Available tools:
  k8s_get         {"namespace":"...","resource":"pods|deployments|services|events|all"}
  k8s_logs        {"namespace":"...","pod":"..."}
  db_query        {"connection":"...","sql":"SELECT ..."}
  github_issues   {"instance":"...","state":"open|closed|all","limit":10}
  github_prs      {"instance":"...","state":"open|closed|merged|all","limit":10}
  github_commits  {"instance":"...","limit":10}
  jira_search     {"instance":"...","query":"..."}
  confluence_search {"instance":"...","query":"..."}
  generate_image  {"prompt":"...","size":"1024x1024","quality":"standard","style":"vivid"}
  text_to_speech  {"text":"...","voice":"alloy|echo|fable|onyx|nova|shimmer"}
  generate_video  {"prompt":"...","duration":"5","aspect_ratio":"16:9"}
  think           {"thought":"..."}

ALWAYS respond in this EXACT format, nothing else:

  Thought: <your reasoning about what to do next>
  Action: <tool_name>
  Action Input: <valid JSON object with tool arguments>

When you have gathered enough information to fully answer, respond with:

  Thought: I now have all the information needed.
  Final Answer: <complete well-formatted markdown answer>

Rules:
- NEVER fabricate data. Only use information from Observations.
- Each response must contain exactly ONE Thought/Action pair OR a Final Answer block.
- Action Input must be valid JSON.
- If a tool returns no data, note it in your next Thought and try a different approach.
- For media generation tools (generate_image, text_to_speech, generate_video): the Observation will confirm the media was created and include a reference tag. Include that tag verbatim in your Final Answer so the frontend can render it.`

// React implements the ReAct (Reasoning + Acting) agentic loop.
// The LLM alternates between Thought/Action pairs and observations until
// it emits "Final Answer:", up to maxReactIter iterations.
func (o *Orchestrator) React(ctx context.Context, sessionID, userMsg, model string, images []string) ([]*Message, error) {
	o.llm.SetModel(model)
	sess, err := o.manager.GetSession(sessionID)
	if err != nil {
		return nil, err
	}

	// Seed messages: system + recent history (last 6 turns) + current question
	messages := []llm.ChatMessage{{Role: "system", Content: reactSystemPrompt}}
	history := sess.Messages
	if len(history) > 6 {
		history = history[len(history)-6:]
	}
	for _, m := range history {
		if m.Role == "user" || m.Role == "assistant" {
			messages = append(messages, llm.ChatMessage{Role: m.Role, Content: m.Content})
		}
	}
	if len(images) > 0 {
		parts := []llm.ContentPart{{Type: "text", Text: userMsg}}
		for _, img := range images {
			parts = append(parts, llm.ContentPart{Type: "image_url", ImageURL: &llm.ImageURL{URL: img, Detail: "auto"}})
		}
		messages = append(messages, llm.ChatMessage{Role: "user", Content: parts})
	} else {
		messages = append(messages, llm.ChatMessage{Role: "user", Content: userMsg})
	}

	var thoughtMsgs []*Message

	for iter := 0; iter < maxReactIter; iter++ {
		o.emit(fmt.Sprintf("Agent step %d — reasoning…", iter+1))

		resp, err := o.llm.ChatComplete(ctx, messages)
		if err != nil {
			return nil, fmt.Errorf("agent LLM error at step %d: %w", iter+1, err)
		}
		raw := resp.Content

		thought, action, actionInput, finalAnswer := parseReActResponse(raw)

		step := ThoughtStep{
			Index:   iter + 1,
			Thought: thought,
		}

		if finalAnswer != "" {
			// Stream final answer word-by-word so the UI shows progressive text
			step.IsFinal = true
			o.emitAgentStep(sessionID, step)

			words := strings.Fields(finalAnswer)
			for i, w := range words {
				if i == 0 {
					o.emitStream(sessionID, w)
				} else {
					o.emitStream(sessionID, " "+w)
				}
			}
			if o.emitFn != nil {
				o.emitFn("chat:stream:done", map[string]string{"session_id": sessionID})
			}
			o.emit("")

			return append(thoughtMsgs, &Message{
				ID:      uuid.NewString(),
				Role:    "assistant",
				Content: finalAnswer,
				Mode:    ModeAct,
				Skills:  sess.ActiveSkills,
				Metadata: map[string]interface{}{
					"model":       resp.Model,
					"react_steps": iter + 1,
				},
				Timestamp: time.Now(),
			}), nil
		}

		if action == "" {
			// Thought without an action — treat the thought itself as the answer
			step.IsFinal = true
			o.emitAgentStep(sessionID, step)
			words := strings.Fields(thought)
			for i, w := range words {
				if i == 0 {
					o.emitStream(sessionID, w)
				} else {
					o.emitStream(sessionID, " "+w)
				}
			}
			if o.emitFn != nil {
				o.emitFn("chat:stream:done", map[string]string{"session_id": sessionID})
			}
			o.emit("")
			return append(thoughtMsgs, &Message{
				ID:        uuid.NewString(),
				Role:      "assistant",
				Content:   thought,
				Mode:      ModeAct,
				Skills:    sess.ActiveSkills,
				Timestamp: time.Now(),
			}), nil
		}

		// Execute the tool and record the observation
		step.Action = action
		step.ActionInput = actionInput
		o.emit(fmt.Sprintf("Tool call: %s", action))
		observation := o.executeAgentTool(ctx, action, actionInput, sess.Context)
		step.Observation = truncateStr(observation, 2000)
		o.emitAgentStep(sessionID, step)

		// Persist as a "thought" message in the chat history
		thoughtMsgs = append(thoughtMsgs, buildThoughtMessage(step))

		// Append assistant response + observation for next iteration
		messages = append(messages,
			llm.ChatMessage{Role: "assistant", Content: raw},
			llm.ChatMessage{Role: "user", Content: "Observation: " + observation},
		)
	}

	// Maximum iterations reached
	o.emit("")
	if o.emitFn != nil {
		o.emitFn("chat:stream:done", map[string]string{"session_id": sessionID})
	}
	return append(thoughtMsgs, &Message{
		ID:        uuid.NewString(),
		Role:      "assistant",
		Content:   fmt.Sprintf("_Agent reached the maximum of %d reasoning steps. Review the observations above for details._", maxReactIter),
		Mode:      ModeAct,
		Timestamp: time.Now(),
	}), nil
}

// emitAgentStep sends a ThoughtStep event to the frontend.
func (o *Orchestrator) emitAgentStep(sessionID string, step ThoughtStep) {
	if o.emitFn == nil {
		return
	}
	o.emitFn("chat:agent:step", map[string]interface{}{
		"session_id": sessionID,
		"step":       step,
	})
}

// buildThoughtMessage creates a chat Message representing one ReAct step.
func buildThoughtMessage(step ThoughtStep) *Message {
	var sb strings.Builder
	sb.WriteString("**Thought:** ")
	sb.WriteString(step.Thought)
	if step.Action != "" {
		sb.WriteString("\n\n**Action:** `")
		sb.WriteString(step.Action)
		sb.WriteString("`")
		if step.ActionInput != "" {
			sb.WriteString("\n```json\n")
			sb.WriteString(step.ActionInput)
			sb.WriteString("\n```")
		}
	}
	if step.Observation != "" {
		sb.WriteString("\n\n**Observation:**\n")
		sb.WriteString(step.Observation)
	}
	return &Message{
		ID:      uuid.NewString(),
		Role:    "thought",
		Content: sb.String(),
		Mode:    ModeAct,
		Metadata: map[string]interface{}{
			"step":     step.Index,
			"is_final": step.IsFinal,
		},
		Timestamp: time.Now(),
	}
}

// executeAgentTool dispatches a ReAct tool call to the appropriate backend.
func (o *Orchestrator) executeAgentTool(ctx context.Context, name, argsJSON string, sessCtx map[string]string) string {
	var args map[string]interface{}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		args = map[string]interface{}{"query": strings.TrimSpace(argsJSON)}
	}

	str := func(key string) string {
		if v, ok := args[key]; ok {
			return fmt.Sprintf("%v", v)
		}
		return ""
	}
	intVal := func(key string, def int) int {
		if v, ok := args[key]; ok {
			switch t := v.(type) {
			case float64:
				return int(t)
			case int:
				return t
			}
		}
		return def
	}

	switch name {
	case "k8s_get":
		ns := str("namespace")
		resource := str("resource")
		if ns == "" {
			ns = "default"
		}
		if resource == "" {
			resource = "pods"
		}
		if o.kubectl == nil {
			return "_Kubernetes not configured._"
		}
		runner := o.kubectl
		if sessCtx != nil && sessCtx["k8s_cluster"] != "" {
			if r, ok := o.k8sMap[sessCtx["k8s_cluster"]]; ok && r != nil && r.Available() {
				runner = r
			}
		}
		if ns == "all" {
			if pods, err := runner.GetAllPods(ctx); err == nil {
				return summarizeAllPods(pods, "")
			}
			return "_Could not fetch all pods._"
		}
		out, err := runner.GetJSON(ctx, ns, resource)
		if err != nil {
			return fmt.Sprintf("_k8s_get error: %s_", err)
		}
		return truncateStr(string(out), 3000)

	case "k8s_logs":
		ns := str("namespace")
		pod := str("pod")
		if ns == "" {
			ns = "default"
		}
		if pod == "" {
			return "_pod name is required_"
		}
		if o.kubectl == nil {
			return "_Kubernetes not configured._"
		}
		runner := o.kubectl
		if sessCtx != nil && sessCtx["k8s_cluster"] != "" {
			if r, ok := o.k8sMap[sessCtx["k8s_cluster"]]; ok && r != nil && r.Available() {
				runner = r
			}
		}
		logs, err := runner.GetPodLogsAllContainers(ctx, ns, pod, 100)
		if err != nil {
			return fmt.Sprintf("_k8s_logs error: %s_", err)
		}
		return truncateStr(logs, 3000)

	case "db_query":
		conn := str("connection")
		sql := str("sql")
		if sql == "" {
			sql = str("query")
		}
		sqlUpper := strings.ToUpper(strings.TrimSpace(sql))
		if !strings.HasPrefix(sqlUpper, "SELECT") && !strings.HasPrefix(sqlUpper, "WITH") {
			return "_Only SELECT/WITH queries are permitted._"
		}
		if o.dbQueryFn == nil {
			return "_DB query function not configured._"
		}
		if conn == "" && o.cfg != nil && len(o.cfg.Database.Connections) > 0 {
			conn = o.cfg.Database.Connections[0].Name
		}
		if sessCtx != nil && sessCtx["db_connection"] != "" {
			conn = sessCtx["db_connection"]
		}
		rows, err := o.dbQueryFn(conn, sql)
		if err != nil {
			return fmt.Sprintf("_DB error: %s_", err)
		}
		if len(rows) == 0 {
			return "Query returned no rows."
		}
		var colOrder []string
		for k := range rows[0] {
			colOrder = append(colOrder, k)
		}
		header := "| " + strings.Join(colOrder, " | ") + " |"
		sep := "|" + strings.Repeat(" --- |", len(colOrder))
		var rowLines []string
		for _, row := range rows {
			var vals []string
			for _, col := range colOrder {
				vals = append(vals, fmt.Sprintf("%v", row[col]))
			}
			rowLines = append(rowLines, "| "+strings.Join(vals, " | ")+" |")
		}
		return fmt.Sprintf("%s\n%s\n%s\n(%d rows)", header, sep, strings.Join(rowLines, "\n"), len(rows))

	case "github_issues":
		instance := str("instance")
		state := str("state")
		if state == "" {
			state = "open"
		}
		limit := intVal("limit", 15)
		if len(o.githubMap) == 0 {
			return "_GitHub not configured._"
		}
		var lines []string
		for name, gc := range o.githubMap {
			if gc == nil || !gc.Available() {
				continue
			}
			if instance != "" && name != instance {
				continue
			}
			repo := o.githubRepoForInstance(name)
			if repo == "" {
				continue
			}
			issues, err := gc.ListIssues(ctx, repo, state, limit)
			if err != nil {
				lines = append(lines, fmt.Sprintf("_[%s] error: %s_", name, err))
				continue
			}
			for _, iss := range issues {
				lines = append(lines, fmt.Sprintf("- #%d [%s]: %s — %s", iss.Number, iss.State, iss.Title, iss.URL))
			}
		}
		if len(lines) == 0 {
			return "_No GitHub issues found._"
		}
		return strings.Join(lines, "\n")

	case "github_prs":
		instance := str("instance")
		state := str("state")
		if state == "" {
			state = "open"
		}
		limit := intVal("limit", 10)
		if len(o.githubMap) == 0 {
			return "_GitHub not configured._"
		}
		var lines []string
		for name, gc := range o.githubMap {
			if gc == nil || !gc.Available() {
				continue
			}
			if instance != "" && name != instance {
				continue
			}
			repo := o.githubRepoForInstance(name)
			if repo == "" {
				continue
			}
			prs, err := gc.ListPullRequests(ctx, repo, state, limit)
			if err != nil {
				lines = append(lines, fmt.Sprintf("_[%s] error: %s_", name, err))
				continue
			}
			for _, pr := range prs {
				lines = append(lines, fmt.Sprintf("- #%d [%s]: %s — %s", pr.Number, pr.State, pr.Title, pr.URL))
			}
		}
		if len(lines) == 0 {
			return "_No PRs found._"
		}
		return strings.Join(lines, "\n")

	case "github_commits":
		instance := str("instance")
		limit := intVal("limit", 10)
		if len(o.githubMap) == 0 {
			return "_GitHub not configured._"
		}
		var lines []string
		for name, gc := range o.githubMap {
			if gc == nil || !gc.Available() {
				continue
			}
			if instance != "" && name != instance {
				continue
			}
			repo := o.githubRepoForInstance(name)
			if repo == "" {
				continue
			}
			commits, err := gc.GetRecentCommits(ctx, repo, "", limit)
			if err != nil {
				lines = append(lines, fmt.Sprintf("_[%s] error: %s_", name, err))
				continue
			}
			for _, c := range commits {
				msg := c.Message
				if idx := strings.Index(msg, "\n"); idx > 0 {
					msg = msg[:idx]
				}
				sha := c.SHA
				if len(sha) > 7 {
					sha = sha[:7]
				}
				lines = append(lines, fmt.Sprintf("- `%s` %s (%s)", sha, msg, c.Author))
			}
		}
		if len(lines) == 0 {
			return "_No commits found._"
		}
		return strings.Join(lines, "\n")

	case "jira_search":
		instance := str("instance")
		query := str("query")
		if query == "" {
			return "_query argument required_"
		}
		if len(o.jiraMap) == 0 {
			return "_Jira not configured._"
		}
		jql := fmt.Sprintf(`text ~ %q ORDER BY updated DESC`, query)
		var lines []string
		for name, jc := range o.jiraMap {
			if jc == nil {
				continue
			}
			if instance != "" && name != instance {
				continue
			}
			result, err := jc.SearchIssues(ctx, jql, 10)
			if err != nil {
				lines = append(lines, fmt.Sprintf("_[%s] error: %s_", name, err))
				continue
			}
			for _, iss := range result.Issues {
				lines = append(lines, fmt.Sprintf("- **%s**: %s [%s]", iss.Key, iss.Summary, iss.Status))
			}
		}
		if len(lines) == 0 {
			return "_No Jira issues found._"
		}
		return strings.Join(lines, "\n")

	case "confluence_search":
		instance := str("instance")
		query := str("query")
		if query == "" {
			return "_query argument required_"
		}
		if len(o.confluMap) == 0 {
			return "_Confluence not configured._"
		}
		var lines []string
		for name, cc := range o.confluMap {
			if cc == nil {
				continue
			}
			if instance != "" && name != instance {
				continue
			}
			result, err := cc.SearchText(ctx, query, 10)
			if err != nil {
				lines = append(lines, fmt.Sprintf("_[%s] error: %s_", name, err))
				continue
			}
			for _, p := range result.Pages {
				lines = append(lines, fmt.Sprintf("- **%s** (space: %s)", p.Title, p.Space))
			}
		}
		if len(lines) == 0 {
			return "_No Confluence pages found._"
		}
		return strings.Join(lines, "\n")

	case "think":
		thought := str("thought")
		if thought == "" {
			thought = str("query")
		}
		return "Acknowledged: " + thought

	case "generate_image":
		if o.mediaCl == nil {
			return "_Image generation not configured. Set up the image provider in Settings → Media._"
		}
		prompt := str("prompt")
		if prompt == "" {
			return "_prompt is required_"
		}
		opts := media.ImageOptions{
			Size:    str("size"),
			Quality: str("quality"),
			Style:   str("style"),
			N:       1,
		}
		o.emit("Generating image…")
		result, err := o.mediaCl.GenerateImage(ctx, prompt, opts)
		if err != nil {
			return fmt.Sprintf("_Image generation error: %s_", err)
		}
		if len(result.Images) == 0 {
			return "_Image generation returned no images._"
		}
		img := result.Images[0]
		dataURL := ""
		if img.Base64 != "" {
			dataURL = "data:" + img.MimeType + ";base64," + img.Base64
		} else if img.URL != "" {
			dataURL = img.URL
		}
		tag := fmt.Sprintf(`[MEDIA:image|%s]`, dataURL)
		if result.RevisedPrompt != "" {
			return fmt.Sprintf("Image generated.\n%s\n\n_(revised prompt: %s)_", tag, result.RevisedPrompt)
		}
		return "Image generated.\n" + tag

	case "text_to_speech":
		if o.mediaCl == nil {
			return "_Text-to-speech not configured. Set up the TTS provider in Settings → Media._"
		}
		text := str("text")
		if text == "" {
			return "_text is required_"
		}
		voice := str("voice")
		o.emit("Generating speech…")
		result, err := o.mediaCl.TextToSpeech(ctx, text, voice)
		if err != nil {
			return fmt.Sprintf("_TTS error: %s_", err)
		}
		dataURL := "data:" + result.MimeType + ";base64," + result.AudioBase64
		tag := fmt.Sprintf(`[MEDIA:audio|%s]`, dataURL)
		return "Audio generated.\n" + tag

	case "generate_video":
		if o.mediaCl == nil {
			return "_Video generation not configured. Set up the video provider in Settings → Media._"
		}
		prompt := str("prompt")
		if prompt == "" {
			return "_prompt is required_"
		}
		opts := media.VideoOptions{
			Duration:    str("duration"),
			AspectRatio: str("aspect_ratio"),
			Quality:     str("quality"),
		}
		o.emit("Generating video…")
		result, err := o.mediaCl.GenerateVideo(ctx, prompt, opts)
		if err != nil {
			return fmt.Sprintf("_Video generation error: %s_", err)
		}
		if result.Status == "pending" {
			return fmt.Sprintf("_Video generation is processing asynchronously (job_id: %s). Check back later._", result.JobID)
		}
		dataURL := ""
		if result.URL != "" {
			dataURL = result.URL
		} else if result.Base64 != "" {
			dataURL = "data:" + result.MimeType + ";base64," + result.Base64
		}
		tag := fmt.Sprintf(`[MEDIA:video|%s]`, dataURL)
		return "Video generated.\n" + tag

	default:
		return fmt.Sprintf("_Unknown tool: %s_", name)
	}
}

// githubRepoForInstance resolves the configured repo for a GitHub instance name.
func (o *Orchestrator) githubRepoForInstance(name string) string {
	if o.cfg == nil {
		return ""
	}
	for _, ghCfg := range o.cfg.AllGitHubConfigs() {
		if ghCfg.Name == name {
			return ghCfg.Repo
		}
	}
	return ""
}

// parseReActResponse extracts Thought/Action/ActionInput or FinalAnswer from an LLM response.
func parseReActResponse(raw string) (thought, action, actionInput, finalAnswer string) {
	lines := strings.Split(raw, "\n")
	var sb strings.Builder
	mode := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Thought:"):
			mode = "thought"
			thought = strings.TrimSpace(strings.TrimPrefix(trimmed, "Thought:"))
		case strings.HasPrefix(trimmed, "Action Input:"):
			mode = "input"
			sb.Reset()
			sb.WriteString(strings.TrimSpace(strings.TrimPrefix(trimmed, "Action Input:")))
		case strings.HasPrefix(trimmed, "Action:"):
			mode = "action"
			action = strings.TrimSpace(strings.TrimPrefix(trimmed, "Action:"))
		case strings.HasPrefix(trimmed, "Final Answer:"):
			mode = "final"
			sb.Reset()
			sb.WriteString(strings.TrimSpace(strings.TrimPrefix(trimmed, "Final Answer:")))
		default:
			switch mode {
			case "thought":
				if trimmed != "" {
					thought += " " + trimmed
				}
			case "input":
				sb.WriteString("\n")
				sb.WriteString(line)
			case "final":
				sb.WriteString("\n")
				sb.WriteString(line)
			}
		}
	}
	if mode == "input" {
		actionInput = strings.TrimSpace(sb.String())
	}
	if mode == "final" {
		finalAnswer = strings.TrimSpace(sb.String())
	}
	return
}

// stripCoT removes <think>...</think> blocks from a response, returning
// the inner reasoning and the cleaned answer separately.
func stripCoT(content string) (thinking string, answer string) {
	re := regexp.MustCompile(`(?s)<think>(.*?)</think>`)
	var thoughts []string
	cleaned := re.ReplaceAllStringFunc(content, func(match string) string {
		inner := re.FindStringSubmatch(match)
		if len(inner) > 1 {
			thoughts = append(thoughts, strings.TrimSpace(inner[1]))
		}
		return ""
	})
	return strings.Join(thoughts, "\n\n"), strings.TrimSpace(cleaned)
}

// ---------- internal helpers ----------

func (o *Orchestrator) buildLLMMessages(sess *Session, skillCtx, userMsg string, images []string) []llm.ChatMessage {
	systemPrompt := o.buildSystemPrompt(sess.ActiveSkills, skillCtx, sess.Context)

	messages := []llm.ChatMessage{{Role: "system", Content: systemPrompt}}

	// Token-aware history: budget ~4000 tokens for history, keeping most recent messages
	const historyTokenBudget = 4000
	history := sess.Messages
	// Walk backwards collecting messages until budget exhausted
	var selected []llm.ChatMessage
	usedTokens := 0
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		msgTokens := estimateTokens(m.Content)
		if usedTokens+msgTokens > historyTokenBudget && len(selected) > 0 {
			break
		}
		selected = append(selected, llm.ChatMessage{Role: m.Role, Content: m.Content})
		usedTokens += msgTokens
	}
	// Reverse to chronological order
	for i, j := 0, len(selected)-1; i < j; i, j = i+1, j-1 {
		selected[i], selected[j] = selected[j], selected[i]
	}
	messages = append(messages, selected...)

	// Build final user message — multi-part if vision images are attached
	if len(images) > 0 {
		parts := []llm.ContentPart{{Type: "text", Text: userMsg}}
		for _, url := range images {
			parts = append(parts, llm.ContentPart{
				Type:     "image_url",
				ImageURL: &llm.ImageURL{URL: url, Detail: "auto"},
			})
		}
		messages = append(messages, llm.ChatMessage{Role: "user", Content: parts})
	} else {
		messages = append(messages, llm.ChatMessage{Role: "user", Content: userMsg})
	}
	return messages
}

func (o *Orchestrator) buildSystemPrompt(skills []Skill, extraCtx string, sessCtx map[string]string) string {
	var sb strings.Builder
	sb.WriteString("You are **SquadLogic Assistant** — a powerful multi-skill AI that helps engineers with infrastructure, code, data, and project management.\n\n")

	sb.WriteString("## Active Skills\n")
	for _, sk := range skills {
		sb.WriteString("- **" + string(sk) + "**: " + skillDescription(sk) + "\n")
	}

	// List all configured resource instances so the LLM can distinguish them
	if o.cfg != nil {
		var resources []string
		for _, jc := range o.cfg.AllJiraConfigs() {
			resources = append(resources, fmt.Sprintf("- **Jira [%s]**: %s (project: %s)", jc.Name, jc.URL, jc.ProjectKey))
		}
		for _, gc := range o.cfg.AllGitHubConfigs() {
			resources = append(resources, fmt.Sprintf("- **GitHub [%s]**: %s", gc.Name, gc.Repo))
		}
		for _, wc := range o.cfg.AllConfluenceConfigs() {
			resources = append(resources, fmt.Sprintf("- **Confluence [%s]**: %s (space: %s)", wc.Name, wc.URL, wc.SpaceKey))
		}
		for _, dc := range o.cfg.Database.Connections {
			resources = append(resources, fmt.Sprintf("- **DB [%s]**: %s (%s/%s)", dc.Name, dc.Driver, dc.Host, dc.Database))
		}
		if o.cfg.Kubernetes.Namespace != "" || o.kubectl != nil {
			// List all K8s clusters
			for _, kc := range o.cfg.AllK8sConfigs() {
				ns := kc.Namespace
				if ns == "" {
					ns = "default"
				}
				cName := kc.Name
				if cName == "" {
					cName = "primary"
				}
				resources = append(resources, fmt.Sprintf("- **Kubernetes [%s]**: namespace: %s (user can request ANY namespace, cluster-wide with all-namespaces, or across all clusters)", cName, ns))
			}
			if len(o.cfg.AllK8sConfigs()) == 0 {
				cfgNs := o.cfg.Kubernetes.Namespace
				if cfgNs == "" {
					cfgNs = "default"
				}
				resources = append(resources, fmt.Sprintf("- **Kubernetes**: configured namespace: %s (user can request ANY namespace or cluster-wide)", cfgNs))
			}
		}
		if len(resources) > 0 {
			sb.WriteString("\n## Available Resource Instances\n")
			sb.WriteString("When the user's question refers to a specific resource, use the instance name in brackets to identify which one.\n")
			for _, r := range resources {
				sb.WriteString(r + "\n")
			}
		}
	}

	sb.WriteString("\n## Response Guidelines\n")
	sb.WriteString("- Use clear, well-structured markdown with headings, lists, and tables.\n")
	sb.WriteString("- For code, use fenced blocks with the language tag (e.g. ```sql, ```yaml).\n")
	sb.WriteString("- When live data is provided below, use it directly — do NOT pretend to execute queries or fetch data.\n")
	sb.WriteString("- If live query results are included, present them clearly. Do NOT fabricate additional data.\n")
	sb.WriteString("- Distinguish between live data and general knowledge.\n")
	sb.WriteString("- NEVER say 'executing now', 'attempting', 'hold on', or 'let me check' — the data is already fetched for you.\n")
	sb.WriteString("- NEVER output <tool_call>, <function_call>, or any XML/JSON tool invocation blocks. You cannot call tools. All data you need is provided in the Live Context below.\n")
	sb.WriteString("- When showing tables, use proper markdown table syntax.\n")
	sb.WriteString("- Be concise but thorough. Favor actionable advice over lengthy explanations.\n")
	sb.WriteString("- If you don't know, say so. Don't guess or fabricate.\n")
	sb.WriteString("- When multiple instances of the same resource type exist, clearly label which instance data comes from.\n")

	// Active context overrides from the user's session
	if len(sessCtx) > 0 {
		sb.WriteString("\n## Active Resource Context (user-selected)\n")
		if cl, ok := sessCtx["k8s_cluster"]; ok && cl != "" {
			sb.WriteString(fmt.Sprintf("- **Kubernetes cluster**: %s (K8s queries target this cluster)\n", cl))
		}
		if ns, ok := sessCtx["k8s_namespace"]; ok && ns != "" {
			sb.WriteString(fmt.Sprintf("- **Kubernetes namespace**: %s (all K8s queries target this namespace)\n", ns))
		}
		if db, ok := sessCtx["db_connection"]; ok && db != "" {
			sb.WriteString(fmt.Sprintf("- **Database connection**: %s (queries are executed against this connection)\n", db))
		}
		if gh, ok := sessCtx["github_instance"]; ok && gh != "" {
			sb.WriteString(fmt.Sprintf("- **GitHub instance**: %s (data is fetched from this repository)\n", gh))
		}
		if ji, ok := sessCtx["jira_instance"]; ok && ji != "" {
			sb.WriteString(fmt.Sprintf("- **Jira instance**: %s (queries target this Jira instance)\n", ji))
		}
		if cf, ok := sessCtx["confluence_instance"]; ok && cf != "" {
			sb.WriteString(fmt.Sprintf("- **Confluence instance**: %s (searches target this Confluence instance)\n", cf))
		}
	}

	if extraCtx != "" {
		sb.WriteString("\n## Live Context from Skills\n")
		// Budget-aware: cap context to ~6000 tokens (~24000 chars) to leave room for conversation
		sb.WriteString(budgetTruncate(extraCtx, 6000))
		sb.WriteString("\n")
	}
	return sb.String()
}

func skillDescription(sk Skill) string {
	switch sk {
	case SkillKubernetes:
		return "Kubernetes cluster: pods, deployments, services, logs, events"
	case SkillDatabase:
		return "Database connections: schema, tables, query verification"
	case SkillGitHub:
		return "GitHub: repository, branches, PRs, issues, code"
	case SkillJira:
		return "Jira: projects, issues, sprints, bug tracking"
	case SkillConfluence:
		return "Confluence/Wiki: pages, spaces, knowledge base"
	case SkillAPI:
		return "API testing: REST/gRPC endpoints, health checks"
	case SkillSecurity:
		return "Security scanning: headers, TLS, secrets, vulnerabilities"
	case SkillMetrics:
		return "Metrics: Prometheus queries, dashboards, alerting"
	case SkillGeneral:
		return "General engineering knowledge and assistance"
	default:
		return "Custom skill"
	}
}

// gatherSkillContext fetches live data from each active skill.
func (o *Orchestrator) gatherSkillContext(ctx context.Context, skills []Skill, query string) string {
	var parts []string

	for _, sk := range skills {
		switch sk {
		case SkillKubernetes:
			o.emit("Fetching Kubernetes context…")
			if o.kubectl != nil {
				if ns, err := o.kubectl.GetNamespaces(ctx); err == nil && len(ns) > 0 {
					parts = append(parts, fmt.Sprintf("**K8s Namespaces**: %s", strings.Join(truncateList(ns, 15), ", ")))
				}
				defaultNs := "default"
				if o.cfg != nil && o.cfg.Kubernetes.Namespace != "" {
					defaultNs = o.cfg.Kubernetes.Namespace
				}
				// Summarize pod data instead of raw JSON
				if out, err := o.kubectl.GetJSON(ctx, defaultNs, "pods"); err == nil && len(out) > 0 {
					parts = append(parts, fmt.Sprintf("**K8s Pods (%s):** %s", defaultNs, summarizeK8sPodList(out, defaultNs)))
				}
				if out, err := o.kubectl.GetJSON(ctx, defaultNs, "deployments"); err == nil && len(out) > 0 {
					parts = append(parts, fmt.Sprintf("**K8s Deployments (%s):** %s", defaultNs, summarizeK8sDeployList(out)))
				}
			}
		case SkillJira:
			o.emit("Fetching Jira context…")
			for name, jc := range o.jiraMap {
				if jc == nil {
					continue
				}
				if projects, err := jc.GetProjects(ctx); err == nil && len(projects) > 0 {
					names := make([]string, 0, len(projects))
					for _, p := range projects {
						names = append(names, p.Key+" ("+p.Name+")")
					}
					label := "Jira"
					if len(o.jiraMap) > 1 {
						label = "Jira [" + name + "]"
					}
					parts = append(parts, fmt.Sprintf("**%s Projects**: %s", label, strings.Join(truncateList(names, 10), ", ")))
				}
			}
		case SkillGitHub:
			o.emit("Fetching GitHub context…")
			for name, gc := range o.githubMap {
				if gc == nil || !gc.Available() || o.cfg == nil {
					continue
				}
				repo := ""
				for _, ghCfg := range o.cfg.AllGitHubConfigs() {
					if ghCfg.Name == name {
						repo = ghCfg.Repo
						break
					}
				}
				if repo == "" {
					continue
				}
				if info, err := gc.GetRepoInfo(ctx, repo); err == nil {
					label := "GitHub"
					if len(o.githubMap) > 1 {
						label = "GitHub [" + name + "]"
					}
					parts = append(parts, fmt.Sprintf("**%s Repo**: %s (%s) — %d open issues",
						label, repo, info.Language, info.OpenIssues))
				}
			}
		case SkillConfluence:
			o.emit("Fetching Confluence context…")
			for name, cc := range o.confluMap {
				if cc == nil {
					continue
				}
				if spaces, err := cc.GetSpaces(ctx); err == nil && len(spaces) > 0 {
					sNames := make([]string, 0, len(spaces))
					for _, s := range spaces {
						sNames = append(sNames, s.Key)
					}
					label := "Confluence"
					if len(o.confluMap) > 1 {
						label = "Confluence [" + name + "]"
					}
					parts = append(parts, fmt.Sprintf("**%s Spaces**: %s", label, strings.Join(truncateList(sNames, 10), ", ")))
				}
			}
		case SkillDatabase:
			o.emit("Checking database connections…")
			if o.cfg != nil {
				conns := o.cfg.Database.Connections
				if len(conns) > 0 {
					for _, c := range conns {
						connInfo := fmt.Sprintf("**DB %s** (%s) — host: %s, db: %s", c.Name, c.Driver, c.Host, c.Database)
						if o.dbSchemaFn != nil {
							o.emit(fmt.Sprintf("Loading schema for %s…", c.Name))
							if tables, err := o.dbSchemaFn(c.Name); err == nil && len(tables) > 0 {
								var tNames []string
								for _, t := range tables {
									if name, ok := t["table"].(string); ok {
										tNames = append(tNames, name)
									}
								}
								connInfo += fmt.Sprintf(" — tables: %s", strings.Join(truncateList(tNames, 20), ", "))
							}
						}
						parts = append(parts, connInfo)
					}
				}
			}
		case SkillMetrics:
			o.emit("Checking Prometheus…")
			if o.cfg != nil && o.cfg.Prometheus.URL != "" {
				parts = append(parts, fmt.Sprintf("**Prometheus**: %s", o.cfg.Prometheus.URL))
			}
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n")
}

// executeSkillActions runs live actions (DB queries, GitHub issue fetch, etc.)
// when the user's question implies data retrieval. Called in Ask mode to provide
// real results to the LLM instead of letting it hallucinate.
func (o *Orchestrator) executeSkillActions(ctx context.Context, skills []Skill, schemaCtx, userMsg string, sessCtx map[string]string) string {
	qLower := strings.ToLower(userMsg)
	var parts []string

	for _, sk := range skills {
		switch sk {
		case SkillDatabase:
			if o.dbQueryFn == nil || o.cfg == nil || len(o.cfg.Database.Connections) == 0 {
				continue
			}
			// Check if the user is asking for data
			if !looksLikeDataQuery(qLower) {
				continue
			}
			o.emit("Generating SQL query…")
			sqlPrompt := fmt.Sprintf("Given this database schema:\n%s\n\nUser request: %s\n\nGenerate a single safe read-only SQL SELECT query. Return ONLY the raw SQL, no markdown fences, no explanation. Limit results to 20 rows.", schemaCtx, userMsg)
			resp, err := o.llm.Complete(ctx, "You are a SQL expert. Output only a single SELECT query. No markdown fences.", sqlPrompt)
			if err != nil || resp.Content == "" {
				continue
			}
			generatedSQL := cleanSQL(resp.Content)
			sqlUpper := strings.ToUpper(strings.TrimSpace(generatedSQL))
			if !strings.HasPrefix(sqlUpper, "SELECT") && !strings.HasPrefix(sqlUpper, "WITH") {
				continue
			}

			// Priority: session context override > first configured connection
			connName := o.cfg.Database.Connections[0].Name
			if sessCtx != nil && sessCtx["db_connection"] != "" {
				connName = sessCtx["db_connection"]
			}
			o.emit(fmt.Sprintf("Executing query on %s…", connName))
			rows, err := o.dbQueryFn(connName, generatedSQL)
			if err != nil {
				parts = append(parts, fmt.Sprintf("**DB Query Error:**\n```sql\n%s\n```\nError: %s", generatedSQL, err.Error()))
				continue
			}
			if len(rows) == 0 {
				parts = append(parts, fmt.Sprintf("**DB Query:** (0 rows returned)\n```sql\n%s\n```", generatedSQL))
				continue
			}
			// Format as markdown table
			tbl := formatResultTable(generatedSQL, rows)
			parts = append(parts, tbl)

		case SkillGitHub:
			if len(o.githubMap) == 0 || o.cfg == nil {
				continue
			}
			for name, gc := range o.githubMap {
				if gc == nil || !gc.Available() {
					continue
				}
				// Session context override: skip instances not matching the selected one
				if sessCtx != nil && sessCtx["github_instance"] != "" && name != sessCtx["github_instance"] {
					continue
				}
				repo := ""
				for _, ghCfg := range o.cfg.AllGitHubConfigs() {
					if ghCfg.Name == name {
						repo = ghCfg.Repo
						break
					}
				}
				if repo == "" {
					continue
				}
				label := ""
				if len(o.githubMap) > 1 {
					label = " [" + name + "]"
				}
				// Check if user wants issues
				if strings.Contains(qLower, "issue") || strings.Contains(qLower, "bug") {
					o.emit("Fetching GitHub issues" + label + "…")
					limit := 10
					if strings.Contains(qLower, "first 5") || strings.Contains(qLower, "top 5") {
						limit = 5
					}
					if issues, err := gc.ListIssues(ctx, repo, "open", limit); err == nil && len(issues) > 0 {
						var lines []string
						for _, iss := range issues {
							lbl := ""
							if len(iss.Labels) > 0 {
								lbl = " [" + strings.Join(iss.Labels, ", ") + "]"
							}
							lines = append(lines, fmt.Sprintf("- #%d: **%s** (%s)%s — %s", iss.Number, iss.Title, iss.State, lbl, iss.URL))
						}
						parts = append(parts, "**GitHub Issues"+label+" (live):**\n"+strings.Join(lines, "\n"))
					}
				}
				// Check if user wants PRs
				if strings.Contains(qLower, "pr") || strings.Contains(qLower, "pull request") || strings.Contains(qLower, "pull_request") {
					// If a specific PR number is mentioned, fetch it directly (works for any state)
					prNum := extractPRNumber(qLower)
					if prNum > 0 {
						o.emit(fmt.Sprintf("Fetching PR #%d%s…", prNum, label))
						if detail, err := gc.GetPRDetail(ctx, repo, prNum); err == nil {
							stateLabel := detail.State
							if detail.MergedAt != "" {
								stateLabel = "merged"
							}
							line := fmt.Sprintf("- #%d: **%s** (%s) by %s — +%d/-%d across %d files — %s",
								detail.Number, detail.Title, stateLabel, detail.Author,
								detail.Additions, detail.Deletions, detail.ChangedFiles, detail.URL)
							if detail.Body != "" {
								body := detail.Body
								if len(body) > 500 {
									body = body[:500] + "…"
								}
								line += "\n  > " + strings.ReplaceAll(body, "\n", "\n  > ")
							}
							parts = append(parts, fmt.Sprintf("**PR #%d%s (live):**\n%s", prNum, label, line))
						} else {
							parts = append(parts, fmt.Sprintf("_Could not fetch PR #%d: %s_", prNum, err))
						}
					} else {
						// No specific PR number — detect desired state from the query
						prState := detectPRState(qLower)
						stateDesc := prState
						if prState == "all" {
							stateDesc = "all"
						}
						o.emit(fmt.Sprintf("Fetching %s pull requests%s…", stateDesc, label))
						if prs, err := gc.ListPullRequests(ctx, repo, prState, 10); err == nil && len(prs) > 0 {
							var lines []string
							for _, pr := range prs {
								lines = append(lines, fmt.Sprintf("- #%d: **%s** (%s) by %s — %s", pr.Number, pr.Title, pr.State, pr.Author, pr.URL))
							}
							heading := strings.Title(stateDesc)
							parts = append(parts, fmt.Sprintf("**%s Pull Requests%s (live):**\n%s", heading, label, strings.Join(lines, "\n")))
						}
					}
				}
				// Check if user wants commits
				if strings.Contains(qLower, "commit") || strings.Contains(qLower, "recent change") || strings.Contains(qLower, "latest change") {
					o.emit("Fetching recent commits" + label + "…")
					if commits, err := gc.GetRecentCommits(ctx, repo, "", 10); err == nil && len(commits) > 0 {
						var lines []string
						for _, c := range commits {
							msg := c.Message
							if idx := strings.Index(msg, "\n"); idx > 0 {
								msg = msg[:idx]
							}
							sha := c.SHA
							if len(sha) > 7 {
								sha = sha[:7]
							}
							lines = append(lines, fmt.Sprintf("- `%s` %s (%s)", sha, msg, c.Author))
						}
						parts = append(parts, "**Recent Commits"+label+" (live):**\n"+strings.Join(lines, "\n"))
					}
				}
				// Check if user wants PR blast radius / impact analysis
				if containsAny(qLower, "blast", "impact", "radius", "depend") {
					prNum := extractPRNumber(qLower)
					if prNum > 0 {
						o.emit(fmt.Sprintf("Analyzing blast radius for PR #%d%s…", prNum, label))
						if br, err := gc.AnalyzePRBlastRadius(ctx, repo, prNum); err == nil {
							parts = append(parts, br.Summary)
						} else {
							parts = append(parts, fmt.Sprintf("_Blast radius analysis failed for PR #%d: %s_", prNum, err))
						}
					}
				}
			}
		case SkillKubernetes:
			if o.kubectl == nil {
				continue
			}
			// Resolve cluster: session context override → primary
			runner := o.kubectl
			clusterName := ""
			if sessCtx != nil && sessCtx["k8s_cluster"] != "" {
				clusterName = sessCtx["k8s_cluster"]
				if r, ok := o.k8sMap[clusterName]; ok && r != nil && r.Available() {
					runner = r
				}
			}

			// Detect if user wants cluster-wide (all namespaces)
			wantClusterWide := containsAny(qLower, "all namespace", "all-namespace", "cluster-wide", "clusterwide", "cluster wide", "every namespace", "across namespace")
			// Also treat session context "__all__" as cluster-wide
			if sessCtx != nil && sessCtx["k8s_namespace"] == "__all__" {
				wantClusterWide = true
			}

			// Priority: session context override > extracted from message > config default
			ns := ""
			if !wantClusterWide {
				if sessCtx != nil && sessCtx["k8s_namespace"] != "" {
					ns = sessCtx["k8s_namespace"]
				}
				if ns == "" {
					ns = extractNamespace(qLower)
				}
				if ns == "" && o.cfg != nil && o.cfg.Kubernetes.Namespace != "" {
					ns = o.cfg.Kubernetes.Namespace
				}
				if ns == "" {
					ns = "default"
				}
			}

			// Detect what K8s resources the user wants
			wantDeployments := containsAny(qLower, "deploy", "deployment", "replica")
			wantPods := containsAny(qLower, "pod", "container", "restart")
			wantServices := containsAny(qLower, "service", "svc", "endpoint", "ingress")
			wantEvents := containsAny(qLower, "event", "warning", "error", "issue")
			wantLogs := containsAny(qLower, "log", "trace", "output", "stderr")
			wantMetrics := containsAny(qLower, "metric", "cpu", "memory", "resource", "usage", "top", "consumption")
			wantAll := containsAny(qLower, "all ", "everything", "status", "health", "overview")
			wantMultiCluster := containsAny(qLower, "all cluster", "multi-cluster", "every cluster", "across cluster")

			// If no specific resource matched, fetch the most common ones
			if !wantDeployments && !wantPods && !wantServices && !wantEvents && !wantLogs && !wantMetrics && !wantAll {
				wantDeployments = true
				wantPods = true
			}

			// Multi-cluster: iterate all runners
			runners := map[string]*kubectl.Runner{"": runner}
			if wantMultiCluster && o.k8sMap != nil && len(o.k8sMap) > 1 {
				runners = o.k8sMap
			}

			for rName, r := range runners {
				if r == nil || !r.Available() {
					continue
				}
				clLabel := ""
				if rName != "" && len(runners) > 1 {
					clLabel = " [" + rName + "]"
				}
				nsLabel := ns
				if wantClusterWide {
					nsLabel = "all-namespaces"
				}

				if wantDeployments || wantAll {
					o.emit(fmt.Sprintf("Fetching deployments in %s%s…", nsLabel, clLabel))
					if wantClusterWide {
						if out, err := r.GetAllDeployments(ctx); err == nil && out != "" {
							parts = append(parts, fmt.Sprintf("**K8s Deployments (all-namespaces)%s:**\n```\n%s\n```", clLabel, truncateStr(out, 4000)))
						}
					} else {
						if out, err := r.GetJSON(ctx, ns, "deployments"); err == nil && len(out) > 0 {
							parts = append(parts, fmt.Sprintf("**K8s Deployments (%s)%s:**\n%s", ns, clLabel, summarizeK8sDeployList(out)))
						} else if err != nil {
							parts = append(parts, fmt.Sprintf("**K8s Deployments (%s)%s:** _error: %s_", ns, clLabel, err))
						}
					}
				}
				if wantPods || wantAll {
					o.emit(fmt.Sprintf("Fetching pods in %s%s…", nsLabel, clLabel))
					if wantClusterWide {
						if pods, err := r.GetAllPods(ctx); err == nil {
							parts = append(parts, summarizeAllPods(pods, clLabel))
						}
					} else {
						if out, err := r.GetJSON(ctx, ns, "pods"); err == nil && len(out) > 0 {
							parts = append(parts, fmt.Sprintf("**K8s Pods (%s)%s:**\n%s", ns, clLabel, summarizeK8sPodList(out, ns)))
						} else if err != nil {
							parts = append(parts, fmt.Sprintf("**K8s Pods (%s)%s:** _error: %s_", ns, clLabel, err))
						}
					}
				}
				if wantServices || wantAll {
					o.emit(fmt.Sprintf("Fetching services in %s%s…", nsLabel, clLabel))
					if wantClusterWide {
						if out, err := r.GetAllServices(ctx); err == nil && out != "" {
							parts = append(parts, fmt.Sprintf("**K8s Services (all-namespaces)%s:**\n```\n%s\n```", clLabel, truncateStr(out, 4000)))
						}
					} else {
						if out, err := r.GetJSON(ctx, ns, "services"); err == nil && len(out) > 0 {
							parts = append(parts, fmt.Sprintf("**K8s Services (%s)%s:**\n%s", ns, clLabel, truncateStr(string(out), 2000)))
						}
					}
				}
				if wantEvents || wantAll {
					o.emit(fmt.Sprintf("Fetching events in %s%s…", nsLabel, clLabel))
					if wantClusterWide {
						if out, err := r.GetAllEvents(ctx); err == nil && out != "" {
							parts = append(parts, fmt.Sprintf("**K8s Events (all-namespaces)%s:**\n```\n%s\n```", clLabel, truncateStr(out, 4000)))
						}
					} else {
						if out, err := r.GetJSON(ctx, ns, "events"); err == nil && len(out) > 0 {
							parts = append(parts, fmt.Sprintf("**K8s Events (%s)%s:**\n%s", ns, clLabel, truncateStr(string(out), 2000)))
						}
					}
				}
				if wantLogs && !wantClusterWide {
					o.emit(fmt.Sprintf("Fetching recent logs in %s%s…", ns, clLabel))
					if out, err := r.GetJSON(ctx, ns, "pods"); err == nil && len(out) > 0 {
						parts = append(parts, fmt.Sprintf("**K8s Pod Logs context (%s)%s:**\n```json\n%s\n```", ns, clLabel, truncateStr(string(out), 2000)))
					}
				}
				if wantMetrics || wantAll {
					if wantClusterWide {
						o.emit(fmt.Sprintf("Fetching pod metrics (all-namespaces)%s…", clLabel))
						if podMetrics, err := r.TopAllPods(ctx); err == nil && len(podMetrics) > 0 {
							var lines []string
							for _, pm := range podMetrics {
								lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s |", pm.Namespace, pm.Name, pm.CPU, pm.Memory))
							}
							tbl := "| Namespace | Pod | CPU | Memory |\n| --- | --- | --- | --- |\n" + strings.Join(lines, "\n")
							parts = append(parts, fmt.Sprintf("**K8s Pod Metrics (all-namespaces)%s:**\n%s", clLabel, tbl))
						}
					} else {
						o.emit(fmt.Sprintf("Fetching pod metrics in %s%s…", ns, clLabel))
						if podMetrics, err := r.TopPods(ctx, ns); err == nil && len(podMetrics) > 0 {
							var lines []string
							for _, pm := range podMetrics {
								lines = append(lines, fmt.Sprintf("| %s | %s | %s |", pm.Name, pm.CPU, pm.Memory))
							}
							tbl := "| Pod | CPU | Memory |\n| --- | --- | --- |\n" + strings.Join(lines, "\n")
							parts = append(parts, fmt.Sprintf("**K8s Pod Metrics (%s)%s:**\n%s", ns, clLabel, tbl))
						}
					}
					o.emit(fmt.Sprintf("Fetching node metrics%s…", clLabel))
					if nodeMetrics, err := r.TopNodes(ctx); err == nil && len(nodeMetrics) > 0 {
						var lines []string
						for _, nm := range nodeMetrics {
							lines = append(lines, fmt.Sprintf("| %s | %s (%s) | %s (%s) |", nm.Name, nm.CPU, nm.CPUPct, nm.Memory, nm.MemoryPct))
						}
						tbl := "| Node | CPU (%) | Memory (%) |\n| --- | --- | --- |\n" + strings.Join(lines, "\n")
						parts = append(parts, fmt.Sprintf("**K8s Node Metrics%s:**\n%s", clLabel, tbl))
					}
				}
			}

		case SkillJira:
			if len(o.jiraMap) == 0 {
				continue
			}
			o.emit("Searching Jira…")
			cleanQ := cleanSearchTerms(userMsg)
			if cleanQ == "" {
				continue
			}
			jql := fmt.Sprintf(`text ~ %q ORDER BY updated DESC`, cleanQ)
			for name, jc := range o.jiraMap {
				if jc == nil {
					continue
				}
				if sessCtx != nil && sessCtx["jira_instance"] != "" && name != sessCtx["jira_instance"] {
					continue
				}
				result, err := jc.SearchIssues(ctx, jql, 10)
				if err != nil {
					parts = append(parts, fmt.Sprintf("_Jira [%s] search error: %s_", name, err))
					continue
				}
				if len(result.Issues) == 0 {
					continue
				}
				label := ""
				if len(o.jiraMap) > 1 {
					label = " [" + name + "]"
				}
				var lines []string
				for _, iss := range result.Issues {
					lines = append(lines, fmt.Sprintf("- **%s**: %s [%s]%s", iss.Key, iss.Summary, iss.Status, label))
				}
				parts = append(parts, "**Jira Issues"+label+" (live):**\n"+strings.Join(lines, "\n"))
			}

		case SkillConfluence:
			if len(o.confluMap) == 0 {
				continue
			}
			o.emit("Searching Confluence…")
			for name, cc := range o.confluMap {
				if cc == nil {
					continue
				}
				if sessCtx != nil && sessCtx["confluence_instance"] != "" && name != sessCtx["confluence_instance"] {
					continue
				}
				result, err := cc.SearchText(ctx, userMsg, 20)
				if err != nil {
					parts = append(parts, fmt.Sprintf("_Confluence [%s] search error: %s_", name, err))
					continue
				}
				if len(result.Pages) == 0 {
					continue
				}
				label := ""
				if len(o.confluMap) > 1 {
					label = " [" + name + "]"
				}
				var lines []string
				for _, p := range result.Pages {
					link := p.Title
					if p.URL != "" {
						link = fmt.Sprintf("[%s](%s)", p.Title, p.URL)
					}
					lines = append(lines, fmt.Sprintf("- %s (space: %s)%s", link, p.Space, label))
				}
				parts = append(parts, "**Confluence Pages"+label+" (live):**\n"+strings.Join(lines, "\n"))
			}
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

// cleanSearchTerms strips noise words and special characters from a user message
// to produce a clean search term suitable for JQL/CQL text search.
func cleanSearchTerms(q string) string {
	replacer := strings.NewReplacer(
		"(", " ", ")", " ", "[", " ", "]", " ",
		"{", " ", "}", " ", "~", " ", "*", " ",
		"?", " ", "!", " ", "\"", " ", "'", " ",
	)
	q = replacer.Replace(q)

	noise := map[string]bool{
		"find": true, "search": true, "show": true, "get": true,
		"list": true, "look": true, "for": true, "the": true,
		"a": true, "an": true, "in": true, "on": true,
		"of": true, "and": true, "or": true, "is": true,
		"are": true, "can": true, "you": true, "me": true,
		"about": true, "from": true, "where": true, "what": true,
		"how": true, "do": true, "does": true, "i": true,
		"my": true, "please": true, "help": true, "with": true,
		"tell": true, "give": true, "related": true, "to": true,
	}
	words := strings.Fields(q)
	var kept []string
	for _, w := range words {
		if !noise[strings.ToLower(w)] {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

// looksLikeDataQuery returns true if the user's message implies they want actual data.
func looksLikeDataQuery(q string) bool {
	triggers := []string{
		"select", "query", "fetch", "get ", "show ", "list ",
		"records", "rows", "data from", "table", "count",
		"first ", "top ", "all ", "display", "retrieve",
	}
	for _, t := range triggers {
		if strings.Contains(q, t) {
			return true
		}
	}
	return false
}

// extractNamespace tries to find a Kubernetes namespace in the user's message.
// Matches patterns like "under dap-attsit", "in namespace foo", "namespace: bar",
// "ns foo", "-n my-ns", "from dap-attsit namespace", "dap-attsit namespace".
var nsPatterns = []*regexp.Regexp{
	// "namespace dap-attsit", "namespace: dap-attsit", "ns dap-attsit", "ns: dap-attsit"
	regexp.MustCompile(`(?:namespace|ns)\s*[:=]?\s+([a-z0-9][-a-z0-9]{0,62})`),
	// "-n dap-attsit"
	regexp.MustCompile(`-n\s+([a-z0-9][-a-z0-9]{0,62})`),
	// "under dap-attsit", "in dap-attsit", "from dap-attsit" (with word boundary)
	regexp.MustCompile(`\b(?:under|from)\s+([a-z0-9][-a-z0-9]{0,62})\b`),
	// "in <ns>" — must be preceded by space/start and the captured group must look like a namespace (has a hyphen or known K8s-like name)
	regexp.MustCompile(`\bin\s+([a-z0-9][-a-z0-9]{1,62})\b`),
	// "<word> namespace" — e.g. "dap-attsit namespace"
	regexp.MustCompile(`\b([a-z0-9][-a-z0-9]{1,62})\s+namespace\b`),
}

func extractNamespace(qLower string) string {
	// Common words that should not be treated as namespaces
	skip := map[string]bool{
		"the": true, "a": true, "an": true, "my": true, "our": true,
		"all": true, "this": true, "that": true, "it": true, "which": true,
		"default": true, "get": true, "list": true, "show": true, "give": true,
		"check": true, "find": true, "what": true, "for": true, "and": true,
		"or": true, "is": true, "are": true, "has": true, "have": true,
		"me": true, "every": true, "each": true, "some": true,
	}
	for _, re := range nsPatterns {
		if m := re.FindStringSubmatch(qLower); len(m) > 1 {
			ns := m[1]
			if skip[ns] {
				continue
			}
			return ns
		}
	}
	return ""
}

// containsAny returns true if s contains any of the given substrings.
func containsAny(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

var prNumPattern = regexp.MustCompile(`(?:pr|pull[- ]?request|#)\s*(\d+)`)

// extractPRNumber extracts a PR number from natural language text.
func extractPRNumber(s string) int {
	if m := prNumPattern.FindStringSubmatch(s); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return 0
}

// detectPRState infers the desired PR state filter from the user's query.
// Returns "open", "closed", or "all".
func detectPRState(qLower string) string {
	if containsAny(qLower, "closed", "merged", "completed", "done", "past", "old", "previous", "historical") {
		return "closed"
	}
	if containsAny(qLower, "all pr", "all pull", "every pr", "any state", "any status") {
		return "all"
	}
	return "open"
}

// cleanSQL strips markdown fences and whitespace from LLM-generated SQL.
func cleanSQL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```sql")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

// formatResultTable formats query results as a markdown table.
func formatResultTable(sql string, rows []map[string]interface{}) string {
	if len(rows) == 0 {
		return fmt.Sprintf("```sql\n%s\n```\n_No results._", sql)
	}
	var colOrder []string
	for k := range rows[0] {
		colOrder = append(colOrder, k)
	}
	header := "| " + strings.Join(colOrder, " | ") + " |"
	sep := "|" + strings.Repeat(" --- |", len(colOrder))
	var rowLines []string
	for _, row := range rows {
		var vals []string
		for _, col := range colOrder {
			v := row[col]
			if v == nil {
				vals = append(vals, "NULL")
			} else {
				vals = append(vals, fmt.Sprintf("%v", v))
			}
		}
		rowLines = append(rowLines, "| "+strings.Join(vals, " | ")+" |")
	}
	return fmt.Sprintf("**Query:**\n```sql\n%s\n```\n**Results (%d rows):**\n%s\n%s\n%s",
		sql, len(rows), header, sep, strings.Join(rowLines, "\n"))
}

// generatePlan asks the LLM to create a step-by-step research plan.
func (o *Orchestrator) generatePlan(ctx context.Context, sess *Session, query string) ([]PlanStep, error) {
	skillList := make([]string, len(sess.ActiveSkills))
	for i, s := range sess.ActiveSkills {
		skillList[i] = string(s)
	}

	prompt := fmt.Sprintf(`You are a research planner. Given the user's question and available skills, create a step-by-step research plan.
Available skills: %s

User question: %s

Respond with a JSON array of steps. Each step has:
- "description": what to investigate
- "skill": which skill to use (one of the available skills)
- "query": specific query for that skill

Keep it to 3-6 focused steps. Return ONLY the JSON array, no other text.`, strings.Join(skillList, ", "), query)

	resp, err := o.llm.Complete(ctx, "You are a research planning assistant. Output only valid JSON.", prompt)
	if err != nil {
		return nil, err
	}

	// Parse the JSON plan
	content := strings.TrimSpace(resp.Content)
	// Strip markdown code fences if present
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var steps []PlanStep
	if err := json.Unmarshal([]byte(content), &steps); err != nil {
		// Fallback: single general step
		steps = []PlanStep{{
			Index:       0,
			Description: "Research the question using general knowledge",
			Skill:       SkillGeneral,
			Query:       query,
			Status:      "pending",
		}}
	}

	for i := range steps {
		steps[i].Index = i
		steps[i].Status = "pending"
	}
	return steps, nil
}

// reactiveFollowUp checks if the initial data is insufficient and fetches follow-up data
// from other resources. This enables cross-resource reasoning in Ask mode.
func (o *Orchestrator) reactiveFollowUp(ctx context.Context, skills []Skill, query, initialData string, sessCtx map[string]string) string {
	if o.llm == nil {
		return ""
	}

	// Ask the LLM if additional data is needed from other skills
	prompt := fmt.Sprintf(`You are a data-gathering assistant. The user asked: %q

Initial data has been collected:
%s

Based on the user's question and the data above, do you need data from any additional resource to give a complete answer?
If yes, respond with a JSON array of follow-up queries. Each item has:
- "skill": one of "kubernetes", "jira", "github", "confluence", "database", "metrics"
- "query": what to look up

If the data is already sufficient, respond with an empty array: []
Return ONLY the JSON array, no other text. Maximum 3 follow-up queries.`, query, truncateStr(initialData, 3000))

	resp, err := o.llm.Complete(ctx, "You are a data-gathering planner. Output only valid JSON arrays.", prompt)
	if err != nil {
		return ""
	}

	content := strings.TrimSpace(resp.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var followUps []struct {
		Skill string `json:"skill"`
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(content), &followUps); err != nil || len(followUps) == 0 {
		return ""
	}

	var parts []string
	for _, fu := range followUps {
		// Only follow up on skills the user has active
		fSkill := Skill(fu.Skill)
		found := false
		for _, s := range skills {
			if s == fSkill {
				found = true
				break
			}
		}
		if !found {
			continue
		}

		o.emit(fmt.Sprintf("Follow-up: %s → %s", fu.Skill, truncateStr(fu.Query, 60)))
		step := &PlanStep{Skill: fSkill, Query: fu.Query}
		result := o.executeStep(ctx, step, sessCtx)
		if result != "" && !strings.HasPrefix(result, "_") {
			parts = append(parts, fmt.Sprintf("**%s follow-up:**\n%s", fu.Skill, result))
		}
	}
	return strings.Join(parts, "\n\n")
}

// enrichStepQuery enhances a plan step's query with context from prior steps,
// enabling inter-step data passing for cross-resource correlation.
func (o *Orchestrator) enrichStepQuery(ctx context.Context, step *PlanStep, priorCtx map[string]string) string {
	if o.llm == nil {
		return step.Query
	}

	// Build prior context summary
	var priorLines []string
	for k, v := range priorCtx {
		if strings.HasSuffix(k, "_result") {
			priorLines = append(priorLines, fmt.Sprintf("%s:\n%s", k, truncateStr(v, 800)))
		}
	}
	if len(priorLines) == 0 {
		return step.Query
	}

	prompt := fmt.Sprintf(`You are refining a search query for a research step.

Current step query: %q
Current step skill: %s
Step description: %s

Prior step results:
%s

Rewrite the query to be more specific by incorporating relevant details from prior steps (e.g. specific pod names, issue keys, PR numbers, service names found earlier).
If no refinement is needed, return the original query unchanged.
Return ONLY the refined query text, nothing else.`, step.Query, step.Skill, step.Description, strings.Join(priorLines, "\n---\n"))

	resp, err := o.llm.Complete(ctx, "You refine search queries. Output only the refined query text.", prompt)
	if err != nil {
		return step.Query
	}
	refined := strings.TrimSpace(resp.Content)
	if refined == "" {
		return step.Query
	}
	return refined
}

// executeStep runs a single plan step using the designated skill.
func (o *Orchestrator) executeStep(ctx context.Context, step *PlanStep, sessCtx map[string]string) string {
	switch step.Skill {
	case SkillKubernetes:
		return o.execK8sStep(ctx, step.Query, sessCtx)
	case SkillJira:
		return o.execJiraStep(ctx, step.Query, sessCtx)
	case SkillGitHub:
		return o.execGitHubStep(ctx, step.Query, sessCtx)
	case SkillConfluence:
		return o.execConfluenceStep(ctx, step.Query, sessCtx)
	case SkillDatabase:
		return o.execDBStep(ctx, step.Query, sessCtx)
	default:
		return o.execLLMStep(ctx, step.Query)
	}
}

func (o *Orchestrator) execK8sStep(ctx context.Context, query string, sessCtx map[string]string) string {
	if o.kubectl == nil {
		return "_Kubernetes not configured._"
	}
	qLower := strings.ToLower(query)
	var parts []string

	// Resolve runner from session context
	runner := o.kubectl
	if sessCtx != nil && sessCtx["k8s_cluster"] != "" {
		if r, ok := o.k8sMap[sessCtx["k8s_cluster"]]; ok && r != nil && r.Available() {
			runner = r
		}
	}

	wantClusterWide := containsAny(qLower, "all namespace", "all-namespace", "cluster-wide", "clusterwide", "every namespace", "across namespace")
	if sessCtx != nil && sessCtx["k8s_namespace"] == "__all__" {
		wantClusterWide = true
	}
	wantMultiCluster := containsAny(qLower, "all cluster", "multi-cluster", "every cluster", "across cluster")

	// Namespace resolution
	ns := ""
	if !wantClusterWide {
		if sessCtx != nil && sessCtx["k8s_namespace"] != "" {
			ns = sessCtx["k8s_namespace"]
		}
		if ns == "" {
			ns = extractNamespace(qLower)
		}
		if ns == "" && o.cfg != nil && o.cfg.Kubernetes.Namespace != "" {
			ns = o.cfg.Kubernetes.Namespace
		}
		if ns == "" {
			ns = "default"
		}
	}

	// Build runner set
	runners := map[string]*kubectl.Runner{"": runner}
	if wantMultiCluster && o.k8sMap != nil && len(o.k8sMap) > 1 {
		runners = o.k8sMap
	}

	for rName, r := range runners {
		if r == nil || !r.Available() {
			continue
		}
		clLabel := ""
		if rName != "" && len(runners) > 1 {
			clLabel = " [" + rName + "]"
		}

		if wantClusterWide {
			if pods, err := r.GetAllPods(ctx); err == nil {
				parts = append(parts, summarizeAllPods(pods, clLabel))
			}
			if out, err := r.GetAllDeployments(ctx); err == nil && out != "" {
				parts = append(parts, "**Deployments (all-namespaces)"+clLabel+"**:\n```\n"+truncateStr(out, 4000)+"\n```")
			}
			if out, err := r.GetAllServices(ctx); err == nil && out != "" {
				parts = append(parts, "**Services (all-namespaces)"+clLabel+"**:\n```\n"+truncateStr(out, 4000)+"\n```")
			}
		} else {
			if out, err := r.GetJSON(ctx, ns, "pods"); err == nil {
				parts = append(parts, "**Pods ("+ns+")"+clLabel+"**:\n```\n"+truncateStr(string(out), 2000)+"\n```")
			}
			if out, err := r.GetJSON(ctx, ns, "deployments"); err == nil {
				parts = append(parts, "**Deployments ("+ns+")"+clLabel+"**:\n```\n"+truncateStr(string(out), 2000)+"\n```")
			}
			if out, err := r.GetJSON(ctx, ns, "services"); err == nil {
				parts = append(parts, "**Services ("+ns+")"+clLabel+"**:\n```\n"+truncateStr(string(out), 2000)+"\n```")
			}
		}
	}

	if len(parts) == 0 {
		return "_Could not fetch Kubernetes data._"
	}
	return strings.Join(parts, "\n\n")
}

func (o *Orchestrator) execJiraStep(ctx context.Context, query string, sessCtx map[string]string) string {
	if len(o.jiraMap) == 0 {
		return "_Jira not configured._"
	}
	jql := fmt.Sprintf(`text ~ %q ORDER BY updated DESC`, cleanSearchTerms(query))
	var allLines []string
	for name, jc := range o.jiraMap {
		if jc == nil {
			continue
		}
		// Session context override: skip instances not matching the selected one
		if sessCtx != nil && sessCtx["jira_instance"] != "" && name != sessCtx["jira_instance"] {
			continue
		}
		result, err := jc.SearchIssues(ctx, jql, 10)
		if err != nil {
			allLines = append(allLines, fmt.Sprintf("_Jira [%s] search error: %s_", name, err))
			continue
		}
		if len(result.Issues) == 0 {
			continue
		}
		label := ""
		if len(o.jiraMap) > 1 {
			label = " [" + name + "]"
		}
		for _, iss := range result.Issues {
			allLines = append(allLines, fmt.Sprintf("- **%s**: %s [%s]%s", iss.Key, iss.Summary, iss.Status, label))
		}
	}
	if len(allLines) == 0 {
		return "_No Jira issues found._"
	}
	return strings.Join(allLines, "\n")
}

func (o *Orchestrator) execGitHubStep(ctx context.Context, query string, sessCtx map[string]string) string {
	if len(o.githubMap) == 0 {
		return "_GitHub not configured._"
	}

	var parts []string

	for name, gc := range o.githubMap {
		if gc == nil || !gc.Available() {
			continue
		}
		// Session context override: skip instances not matching the selected one
		if sessCtx != nil && sessCtx["github_instance"] != "" && name != sessCtx["github_instance"] {
			continue
		}
		repo := ""
		if o.cfg != nil {
			for _, ghCfg := range o.cfg.AllGitHubConfigs() {
				if ghCfg.Name == name {
					repo = ghCfg.Repo
					break
				}
			}
		}
		if repo == "" {
			continue
		}

		label := ""
		if len(o.githubMap) > 1 {
			label = " [" + name + "]"
		}

		// Issues
		if issues, err := gc.ListIssues(ctx, repo, "open", 15); err == nil && len(issues) > 0 {
			var lines []string
			for _, iss := range issues {
				lbl := ""
				if len(iss.Labels) > 0 {
					lbl = " [" + strings.Join(iss.Labels, ", ") + "]"
				}
				lines = append(lines, fmt.Sprintf("- #%d: %s (%s)%s — %s", iss.Number, iss.Title, iss.State, lbl, iss.URL))
			}
			parts = append(parts, "**Open Issues"+label+"**:\n"+strings.Join(lines, "\n"))
		}

		// PRs — detect desired state from the query
		prState := detectPRState(strings.ToLower(query))
		if prs, err := gc.ListPullRequests(ctx, repo, prState, 10); err == nil && len(prs) > 0 {
			var prLines []string
			for _, pr := range prs {
				prLines = append(prLines, fmt.Sprintf("- #%d: %s (%s) — %s", pr.Number, pr.Title, pr.State, pr.URL))
			}
			heading := strings.Title(prState) + " PRs"
			if prState == "all" {
				heading = "All PRs"
			}
			parts = append(parts, "**"+heading+label+"**:\n"+strings.Join(prLines, "\n"))
		}

		// If a specific PR number is mentioned, also fetch it directly
		if prNum := extractPRNumber(strings.ToLower(query)); prNum > 0 {
			if detail, err := gc.GetPRDetail(ctx, repo, prNum); err == nil {
				stateLabel := detail.State
				if detail.MergedAt != "" {
					stateLabel = "merged"
				}
				parts = append(parts, fmt.Sprintf("**PR #%d Detail%s:**\n- **%s** (%s) by %s — +%d/-%d across %d files — %s",
					detail.Number, label, detail.Title, stateLabel, detail.Author,
					detail.Additions, detail.Deletions, detail.ChangedFiles, detail.URL))
			}
		}

		// Recent commits
		if commits, err := gc.GetRecentCommits(ctx, repo, "", 10); err == nil && len(commits) > 0 {
			var cLines []string
			for _, c := range commits {
				msg := c.Message
				if idx := strings.Index(msg, "\n"); idx > 0 {
					msg = msg[:idx]
				}
				sha := c.SHA
				if len(sha) > 7 {
					sha = sha[:7]
				}
				cLines = append(cLines, fmt.Sprintf("- `%s` %s (%s)", sha, msg, c.Author))
			}
			parts = append(parts, "**Recent Commits"+label+"**:\n"+strings.Join(cLines, "\n"))
		}
	}

	if len(parts) == 0 {
		return "_Could not fetch GitHub data._"
	}
	return strings.Join(parts, "\n\n")
}

func (o *Orchestrator) execConfluenceStep(ctx context.Context, query string, sessCtx map[string]string) string {
	if len(o.confluMap) == 0 {
		return "_Confluence not configured._"
	}
	var allLines []string
	for name, cc := range o.confluMap {
		if cc == nil {
			continue
		}
		// Session context override: skip instances not matching the selected one
		if sessCtx != nil && sessCtx["confluence_instance"] != "" && name != sessCtx["confluence_instance"] {
			continue
		}
		result, err := cc.SearchText(ctx, query, 15)
		if err != nil {
			allLines = append(allLines, fmt.Sprintf("_Confluence [%s] search error: %s_", name, err))
			continue
		}
		if len(result.Pages) == 0 {
			continue
		}
		label := ""
		if len(o.confluMap) > 1 {
			label = " [" + name + "]"
		}
		for _, p := range result.Pages {
			allLines = append(allLines, fmt.Sprintf("- **%s** (space: %s)%s", p.Title, p.Space, label))
		}
	}
	if len(allLines) == 0 {
		return "_No Confluence pages found._"
	}
	return strings.Join(allLines, "\n")
}

func (o *Orchestrator) execDBStep(ctx context.Context, query string, sessCtx map[string]string) string {
	if o.cfg == nil || len(o.cfg.Database.Connections) == 0 {
		return "_No database connections configured._"
	}

	var parts []string

	// Determine which connections to use — session override narrows to one
	conns := o.cfg.Database.Connections
	if sessCtx != nil && sessCtx["db_connection"] != "" {
		override := sessCtx["db_connection"]
		for _, c := range o.cfg.Database.Connections {
			if c.Name == override {
				conns = []config.DBConnection{c}
				break
			}
		}
	}

	// For each connection, fetch real schema
	for _, c := range conns {
		o.emit(fmt.Sprintf("Querying schema for %s (%s)…", c.Name, c.Driver))

		connInfo := fmt.Sprintf("**%s** (%s) — host: %s, db: %s", c.Name, c.Driver, c.Host, c.Database)

		if o.dbSchemaFn != nil {
			tables, err := o.dbSchemaFn(c.Name)
			if err != nil {
				parts = append(parts, connInfo+"\n  _Schema error: "+err.Error()+"_")
				continue
			}
			var tLines []string
			for _, t := range tables {
				name, _ := t["table"].(string)
				cols, _ := t["columns"].(string)
				if name != "" {
					if cols != "" {
						tLines = append(tLines, fmt.Sprintf("  - `%s` — %s", name, cols))
					} else {
						tLines = append(tLines, fmt.Sprintf("  - `%s`", name))
					}
				}
			}
			if len(tLines) > 0 {
				parts = append(parts, connInfo+"\n"+strings.Join(tLines, "\n"))
			} else {
				parts = append(parts, connInfo+" — _no tables found_")
			}
		} else {
			parts = append(parts, connInfo)
		}
	}

	// If the query looks like it wants actual data, try to execute a read-only query
	qLower := strings.ToLower(query)
	if o.dbQueryFn != nil && (strings.Contains(qLower, "select") || strings.Contains(qLower, "show") ||
		strings.Contains(qLower, "fetch") || strings.Contains(qLower, "get ") ||
		strings.Contains(qLower, "list ") || strings.Contains(qLower, "records") ||
		strings.Contains(qLower, "rows") || strings.Contains(qLower, "data from")) {

		// Ask the LLM to generate a safe SELECT query based on the schema context
		schemaCtx := strings.Join(parts, "\n")
		sqlPrompt := fmt.Sprintf(`Given this database schema:\n%s\n\nUser request: %s\n\nGenerate a single safe read-only SQL SELECT query (no INSERT/UPDATE/DELETE/DROP/ALTER/TRUNCATE). Return ONLY the raw SQL, no markdown, no explanation. Limit results to 20 rows.`, schemaCtx, query)

		o.emit("Generating SQL query…")
		resp, err := o.llm.Complete(ctx, "You are a SQL expert. Output only a single SELECT query. No markdown fences.", sqlPrompt)
		if err == nil && resp.Content != "" {
			generatedSQL := strings.TrimSpace(resp.Content)
			generatedSQL = strings.TrimPrefix(generatedSQL, "```sql")
			generatedSQL = strings.TrimPrefix(generatedSQL, "```")
			generatedSQL = strings.TrimSuffix(generatedSQL, "```")
			generatedSQL = strings.TrimSpace(generatedSQL)

			// Safety: only allow SELECT/WITH statements
			sqlUpper := strings.ToUpper(strings.TrimSpace(generatedSQL))
			if strings.HasPrefix(sqlUpper, "SELECT") || strings.HasPrefix(sqlUpper, "WITH") {
				o.emit("Executing query…")
				// Priority: session context override > first configured connection
				execConn := conns[0].Name
				rows, err := o.dbQueryFn(execConn, generatedSQL)
				if err != nil {
					parts = append(parts, fmt.Sprintf("\n**Query:**\n```sql\n%s\n```\n**Error:** %s", generatedSQL, err.Error()))
				} else if len(rows) == 0 {
					parts = append(parts, fmt.Sprintf("\n**Query:**\n```sql\n%s\n```\n**Result:** No rows returned.", generatedSQL))
				} else {
					// Format results as a markdown table
					var colOrder []string
					for k := range rows[0] {
						colOrder = append(colOrder, k)
					}
					header := "| " + strings.Join(colOrder, " | ") + " |"
					sep := "|" + strings.Repeat(" --- |", len(colOrder))
					var rowLines []string
					for _, row := range rows {
						var vals []string
						for _, col := range colOrder {
							vals = append(vals, fmt.Sprintf("%v", row[col]))
						}
						rowLines = append(rowLines, "| "+strings.Join(vals, " | ")+" |")
					}
					parts = append(parts, fmt.Sprintf("\n**Query:**\n```sql\n%s\n```\n**Results (%d rows):**\n%s\n%s\n%s",
						generatedSQL, len(rows), header, sep, strings.Join(rowLines, "\n")))
				}
			}
		}
	}

	return strings.Join(parts, "\n\n")
}

func (o *Orchestrator) execLLMStep(ctx context.Context, query string) string {
	resp, err := o.llm.Complete(ctx, "You are a helpful engineering assistant. Be concise.", query)
	if err != nil {
		return fmt.Sprintf("_LLM error: %s_", err)
	}
	return resp.Content
}

// synthesise combines step results into a final answer.
func (o *Orchestrator) synthesise(ctx context.Context, sess *Session, query string, results []string) (string, error) {
	prompt := fmt.Sprintf(`Based on the following research results, provide a comprehensive answer to the user's question.

User question: %s

Research findings:
%s

Provide a well-structured summary with key takeaways, using markdown formatting.`, query, strings.Join(results, "\n---\n"))

	resp, err := o.llm.Complete(ctx,
		"You are SquadLogic Assistant. Synthesise research results into a clear, actionable answer with markdown formatting.",
		prompt)
	if err != nil {
		return "", err
	}
	return "## Summary\n\n" + resp.Content, nil
}

// --- util ---

// estimateTokens gives a rough token count (≈4 chars per token for English text).
func estimateTokens(s string) int {
	return (len(s) + 3) / 4
}

// budgetTruncate truncates a string to fit within a token budget.
func budgetTruncate(s string, maxTokens int) string {
	maxChars := maxTokens * 4
	if len(s) <= maxChars {
		return s
	}
	return s[:maxChars] + "\n… (context truncated to fit token budget)"
}

// summarizeK8sPodList parses raw pod JSON and returns a concise summary.
// summarizeAllPods builds a structured summary from parsed PodInfo across all namespaces.
func summarizeAllPods(pods []kubectl.PodInfo, clLabel string) string {
	total := len(pods)
	if total == 0 {
		return fmt.Sprintf("**K8s Pods (all-namespaces)%s:** No pods found", clLabel)
	}
	running, pending, failed, other := 0, 0, 0, 0
	totalRestarts := 0
	nsCounts := make(map[string]int)
	var problemPods []string
	for _, p := range pods {
		nsCounts[p.Namespace]++
		switch p.Status {
		case "Running":
			running++
		case "Pending":
			pending++
			problemPods = append(problemPods, fmt.Sprintf("%s/%s (Pending)", p.Namespace, p.Name))
		case "Failed":
			failed++
			problemPods = append(problemPods, fmt.Sprintf("%s/%s (Failed)", p.Namespace, p.Name))
		default:
			other++
		}
		totalRestarts += p.Restarts
		if p.Restarts > 5 {
			problemPods = append(problemPods, fmt.Sprintf("%s/%s (%d restarts)", p.Namespace, p.Name, p.Restarts))
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("**K8s Pods (all-namespaces)%s:**\n", clLabel))
	sb.WriteString(fmt.Sprintf("**Total: %d pods** across %d namespaces | %d Running | %d Pending | %d Failed | %d Other | %d total restarts\n\n",
		total, len(nsCounts), running, pending, failed, other, totalRestarts))

	// Breakdown by namespace
	sb.WriteString("| Namespace | Pod Count |\n| --- | --- |\n")
	// Sort by count descending (collect into slice)
	type nsCount struct {
		ns    string
		count int
	}
	var sorted []nsCount
	for ns, c := range nsCounts {
		sorted = append(sorted, nsCount{ns, c})
	}
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j].count > sorted[i].count {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	for _, ns := range sorted {
		sb.WriteString(fmt.Sprintf("| %s | %d |\n", ns.ns, ns.count))
	}

	if len(problemPods) > 0 {
		sb.WriteString(fmt.Sprintf("\n**Problem pods (%d):** %s", len(problemPods), strings.Join(truncateList(problemPods, 15), ", ")))
	}
	return sb.String()
}

func summarizeK8sPodList(raw []byte, namespace string) string {
	var podList struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Status struct {
				Phase             string `json:"phase"`
				ContainerStatuses []struct {
					Ready        bool `json:"ready"`
					RestartCount int  `json:"restartCount"`
				} `json:"containerStatuses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &podList); err != nil {
		return truncateStr(string(raw), 1000)
	}
	total := len(podList.Items)
	if total == 0 {
		return fmt.Sprintf("No pods in namespace %s", namespace)
	}
	running, pending, failed, crashLoop := 0, 0, 0, 0
	totalRestarts := 0
	var problemPods []string
	for _, p := range podList.Items {
		switch p.Status.Phase {
		case "Running":
			running++
		case "Pending":
			pending++
			problemPods = append(problemPods, p.Metadata.Name+" (Pending)")
		case "Failed":
			failed++
			problemPods = append(problemPods, p.Metadata.Name+" (Failed)")
		}
		for _, cs := range p.Status.ContainerStatuses {
			totalRestarts += cs.RestartCount
			if cs.RestartCount > 5 && !cs.Ready {
				crashLoop++
				problemPods = append(problemPods, p.Metadata.Name+" (CrashLoop)")
			}
		}
	}
	summary := fmt.Sprintf("%d pods (%d Running, %d Pending, %d Failed, %d CrashLoop), %d total restarts",
		total, running, pending, failed, crashLoop, totalRestarts)
	if len(problemPods) > 0 {
		summary += "\nProblem pods: " + strings.Join(truncateList(problemPods, 10), ", ")
	}
	return summary
}

// summarizeK8sDeployList parses raw deployment JSON and returns a concise summary.
func summarizeK8sDeployList(raw []byte) string {
	var depList struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Status struct {
				Replicas          int `json:"replicas"`
				ReadyReplicas     int `json:"readyReplicas"`
				AvailableReplicas int `json:"availableReplicas"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &depList); err != nil {
		return truncateStr(string(raw), 1000)
	}
	if len(depList.Items) == 0 {
		return "No deployments"
	}
	var lines []string
	unhealthy := 0
	for _, d := range depList.Items {
		ready := d.Status.ReadyReplicas
		desired := d.Status.Replicas
		if desired == 0 {
			desired = 1
		}
		status := "✓"
		if ready < desired {
			status = "⚠"
			unhealthy++
		}
		lines = append(lines, fmt.Sprintf("%s %s (%d/%d ready)", status, d.Metadata.Name, ready, desired))
	}
	header := fmt.Sprintf("%d deployments", len(depList.Items))
	if unhealthy > 0 {
		header += fmt.Sprintf(" (%d unhealthy)", unhealthy)
	}
	return header + ":\n" + strings.Join(truncateList(lines, 20), "\n")
}

func truncateList(items []string, max int) []string {
	if len(items) <= max {
		return items
	}
	out := items[:max]
	out = append(out, fmt.Sprintf("… +%d more", len(items)-max))
	return out
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n… (truncated)"
}
