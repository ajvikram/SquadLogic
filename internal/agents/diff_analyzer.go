package agents

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/utils"
)

// DiffAnalyzer analyzes git diffs to identify what changed when tests start failing.
type DiffAnalyzer struct {
	BaseAgent
}

// NewDiffAnalyzer creates a DiffAnalyzer agent.
func NewDiffAnalyzer(eventBus *core.EventBus, deps *Deps) *DiffAnalyzer {
	return &DiffAnalyzer{
		BaseAgent: NewBaseAgent(
			"DiffAnalyzer",
			"Analyze git diffs and deployment changes to pinpoint what broke a failing test",
			[]string{"git_diff", "commit_log", "blame", "change_summary"},
			eventBus,
			deps,
		),
	}
}

func (d *DiffAnalyzer) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	d.setStatus(core.AgentStatusRunning)
	defer d.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	repoPath, _ := job.Params["repo_path"].(string)
	base, _ := job.Params["base"].(string)
	head, _ := job.Params["head"].(string)
	file, _ := job.Params["file"].(string)
	ownerRepo, _ := job.Params["owner_repo"].(string)
	since, _ := job.Params["since"].(string)

	if action == "" {
		action = "git_diff"
	}

	d.emitProgress(ctx, 0.1, fmt.Sprintf("DiffAnalyzer: %s", action))

	data := map[string]interface{}{
		"action": action,
	}

	switch action {
	case "git_diff":
		diff, err := d.gitDiff(ctx, repoPath, base, head, file)
		if err != nil {
			return d.failResult(job, err)
		}
		data["diff"] = diff
		data["summary"] = d.summarizeDiff(diff)

	case "commit_log":
		if since == "" {
			since = "7 days ago"
		}
		log, err := d.commitLog(ctx, repoPath, since, file)
		if err != nil {
			return d.failResult(job, err)
		}
		data["commits"] = log

	case "blame":
		if file == "" {
			return d.failResult(job, fmt.Errorf("blame requires a file path"))
		}
		blame, err := d.gitBlame(ctx, repoPath, file)
		if err != nil {
			return d.failResult(job, err)
		}
		data["blame"] = blame

	case "change_summary":
		// Use GitHub API for remote repos
		if ownerRepo != "" {
			summary, err := d.githubChangeSummary(ctx, ownerRepo, base, head)
			if err != nil {
				return d.failResult(job, err)
			}
			data["summary"] = summary
		} else {
			diff, err := d.gitDiff(ctx, repoPath, base, head, "")
			if err != nil {
				return d.failResult(job, err)
			}
			data["summary"] = d.summarizeDiff(diff)
		}

	case "llm_analyze":
		diff, err := d.gitDiff(ctx, repoPath, base, head, file)
		if err != nil {
			return d.failResult(job, err)
		}
		analysis, err := d.llmAnalyze(ctx, diff, job)
		if err != nil {
			data["diff"] = diff
			data["analysis"] = "LLM analysis unavailable: " + err.Error()
		} else {
			data["diff"] = diff
			data["analysis"] = analysis
		}
	}

	d.emitProgress(ctx, 1.0, "DiffAnalyzer: complete")

	return &core.Result{
		ID:          uuid.New().String(),
		JobID:       job.ID,
		AgentName:   d.name,
		Status:      core.AgentStatusSuccess,
		Data:        data,
		CompletedAt: time.Now(),
	}, nil
}

func (d *DiffAnalyzer) gitDiff(ctx context.Context, repoPath, base, head, file string) (string, error) {
	if base == "" {
		base = "HEAD~1"
	}
	if head == "" {
		head = "HEAD"
	}
	args := []string{"diff", "--stat", "--patch", base, head}
	if file != "" {
		args = append(args, "--", file)
	}
	return d.runGit(ctx, repoPath, args...)
}

func (d *DiffAnalyzer) commitLog(ctx context.Context, repoPath, since, file string) (string, error) {
	args := []string{"log", "--oneline", "--since=" + since, "--no-merges", "-50"}
	if file != "" {
		args = append(args, "--", file)
	}
	return d.runGit(ctx, repoPath, args...)
}

func (d *DiffAnalyzer) gitBlame(ctx context.Context, repoPath, file string) (string, error) {
	return d.runGit(ctx, repoPath, "blame", "--date=short", file)
}

func (d *DiffAnalyzer) runGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	utils.HideWindow(cmd)
	if repoPath != "" {
		cmd.Dir = repoPath
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %s %v", args[0], stderr.String(), err)
	}
	out := stdout.String()
	// Truncate very large diffs
	if len(out) > 50000 {
		out = out[:50000] + "\n... (truncated, diff too large)"
	}
	return out, nil
}

func (d *DiffAnalyzer) summarizeDiff(diff string) string {
	lines := strings.Split(diff, "\n")
	filesChanged := 0
	additions := 0
	deletions := 0
	var changedFiles []string

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git") {
			filesChanged++
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				changedFiles = append(changedFiles, strings.TrimPrefix(parts[3], "b/"))
			}
		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			additions++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			deletions++
		}
	}

	summary := fmt.Sprintf("Changed files: %d, Additions: %d, Deletions: %d", filesChanged, additions, deletions)
	if len(changedFiles) > 0 && len(changedFiles) <= 20 {
		summary += "\nFiles: " + strings.Join(changedFiles, ", ")
	} else if len(changedFiles) > 20 {
		summary += fmt.Sprintf("\nFiles (showing 20 of %d): %s", len(changedFiles), strings.Join(changedFiles[:20], ", "))
	}
	return summary
}

func (d *DiffAnalyzer) githubChangeSummary(ctx context.Context, ownerRepo, base, head string) (string, error) {
	if d.deps.GitHubMap == nil {
		return "", fmt.Errorf("no GitHub clients configured")
	}
	for _, gc := range d.deps.GitHubMap {
		if gc == nil || !gc.Available() {
			continue
		}
		if base == "" {
			base = "main"
		}
		if head == "" {
			head = "HEAD"
		}
		diff, err := gc.CompareBranches(ctx, ownerRepo, base, head)
		if err != nil {
			continue
		}
		return diff, nil
	}
	return "", fmt.Errorf("no available GitHub client for comparison")
}

func (d *DiffAnalyzer) llmAnalyze(ctx context.Context, diff string, job *core.Job) (string, error) {
	if d.deps.LLM == nil {
		return "", fmt.Errorf("LLM client not configured")
	}

	failureContext, _ := job.Params["failure_context"].(string)
	prompt := "Analyze the following git diff and identify what changes could have caused a failure.\n\n"
	if failureContext != "" {
		prompt += "Failure context: " + failureContext + "\n\n"
	}
	// Truncate diff for LLM context window
	if len(diff) > 8000 {
		diff = diff[:8000] + "\n... (truncated)"
	}
	prompt += "Diff:\n" + diff

	resp, err := d.deps.LLM.Complete(ctx, "You are a senior developer analyzing code changes.", prompt)
	if err != nil {
		return "", err
	}
	return resp.Content, nil
}

func (d *DiffAnalyzer) failResult(job *core.Job, err error) (*core.Result, error) {
	return &core.Result{
		ID:          uuid.New().String(),
		JobID:       job.ID,
		AgentName:   d.name,
		Status:      core.AgentStatusFailed,
		Data:        map[string]interface{}{"error": err.Error()},
		CompletedAt: time.Now(),
	}, nil
}
