package k8sai

import (
	"context"
	"fmt"
	"strings"

	"github.com/squadlogic/squadlogic/internal/llm"
)

// Service provides AI-powered Kubernetes assistance using an LLM backend.
type Service struct {
	llm *llm.Client
}

// New creates a K8s AI service.
func New(llmClient *llm.Client) *Service {
	return &Service{llm: llmClient}
}

// Available returns true if the LLM backend is configured and reachable.
func (s *Service) Available() bool {
	return s.llm != nil && s.llm.Available()
}

const k8sExpert = `You are an expert Kubernetes engineer and SRE with deep knowledge of Kubernetes architecture, security, and operational best practices. You are precise, concise, and actionable.

`

// Generate produces Kubernetes YAML from a natural language description.
func (s *Service) Generate(ctx context.Context, description string) (string, error) {
	system := k8sExpert + `Generate a complete, production-ready Kubernetes YAML manifest from the user's description.

Best practices to follow:
- Use current stable API versions (apps/v1, v1, networking.k8s.io/v1, etc.)
- Include metadata labels (app, version)
- Set resource requests AND limits
- Add liveness and readiness probes for workloads
- Use a restrictive securityContext (runAsNonRoot: true, readOnlyRootFilesystem: true, drop ALL capabilities)
- Add relevant annotations

Output ONLY the raw YAML. No markdown code fences, no explanation text.
If multiple resources are needed, separate them with ---`

	resp, err := s.llm.Complete(ctx, system, description)
	if err != nil {
		return "", fmt.Errorf("generate: %w", err)
	}
	return cleanYAML(resp.Content), nil
}

// Explain provides a plain-English explanation of a Kubernetes manifest.
func (s *Service) Explain(ctx context.Context, yaml string) (string, error) {
	system := k8sExpert + `Explain the Kubernetes manifest clearly and concisely.

Structure your response:

**Summary**: One line — what this resource does.

**Configuration**:
- Key settings (replicas, images, ports, volumes, env vars, etc.)

**Security**:
- Security context, RBAC implications, network exposure

**Concerns**:
- Any issues, anti-patterns, or missing best practices

Use bullet points. Be concise.`

	resp, err := s.llm.Complete(ctx, system, "Explain this Kubernetes manifest:\n\n"+yaml)
	if err != nil {
		return "", fmt.Errorf("explain: %w", err)
	}
	return resp.Content, nil
}

// Validate checks YAML for issues and suggests fixes.
func (s *Service) Validate(ctx context.Context, yaml string) (string, error) {
	system := k8sExpert + `Analyze the Kubernetes YAML for problems. Check for:

1. Invalid or deprecated API versions
2. Missing required fields
3. Missing resource limits/requests
4. Missing health probes for workloads
5. Incorrect indentation or YAML syntax issues
6. Missing labels or mismatched selectors
7. Port mismatches between containers and services
8. Invalid image references

Respond in this exact format:

**Issues Found**:
(List each issue with severity: 🔴 Critical, 🟡 Warning, 🔵 Info)

**Fixed YAML**:
(The corrected YAML if changes are needed — raw YAML, no code fences)

If no issues found, respond with "✅ No issues found — manifest looks good." and echo the YAML unchanged.`

	resp, err := s.llm.Complete(ctx, system, "Validate this Kubernetes YAML:\n\n"+yaml)
	if err != nil {
		return "", fmt.Errorf("validate: %w", err)
	}
	return resp.Content, nil
}

// SecurityScan audits a manifest for security best practices.
func (s *Service) SecurityScan(ctx context.Context, yaml string) (string, error) {
	system := k8sExpert + `You are a Kubernetes security specialist. Audit the manifest for security issues.

Check for:
1. Containers running as root (missing runAsNonRoot: true)
2. Privileged container mode
3. Missing securityContext entirely
4. Writable root filesystem (missing readOnlyRootFilesystem: true)
5. Extra Linux capabilities (should drop ALL, add only needed ones)
6. hostNetwork, hostPID, hostIPC usage
7. Missing resource limits (DoS risk)
8. Sensitive volume mounts (/var/run/docker.sock, host paths)
9. Missing NetworkPolicy implications
10. Use of :latest or missing image tag
11. Missing image pull policy
12. Secrets exposed as env vars instead of secret volume references
13. Service account token auto-mount when not needed

For each issue provide:
- 🔴/🟡/🔵 Severity
- What the issue is
- How to fix it

End with:
**Security Score**: X/10

**Hardened YAML**:
(All fixes applied — raw YAML, no code fences)`

	resp, err := s.llm.Complete(ctx, system, "Security audit this Kubernetes manifest:\n\n"+yaml)
	if err != nil {
		return "", fmt.Errorf("security scan: %w", err)
	}
	return resp.Content, nil
}

// Troubleshoot analyzes a resource's state and suggests remediation.
func (s *Service) Troubleshoot(ctx context.Context, kind, name, yaml, describe, events, logs string) (string, error) {
	system := k8sExpert + `You are diagnosing a Kubernetes resource issue. Analyze ALL provided context (YAML definition, describe output, events, and container logs) to identify the root cause and provide actionable remediation.

Structure your response:

**Diagnosis**: What is wrong and what symptoms are visible.

**Root Cause**: The specific underlying issue.

**Remediation**: Step-by-step fix instructions.

**Commands**: Any kubectl commands the user should run.

**Fixed YAML**: If a manifest change is needed, provide the corrected YAML (raw YAML, no code fences).

Be specific. Reference actual error messages, event reasons, and log lines from the provided context.`

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "Diagnose this %s \"%s\":\n\n", kind, name)
	if yaml != "" {
		fmt.Fprintf(&userPrompt, "### Resource YAML:\n%s\n\n", yaml)
	}
	if describe != "" {
		fmt.Fprintf(&userPrompt, "### Describe Output:\n%s\n\n", describe)
	}
	if events != "" {
		fmt.Fprintf(&userPrompt, "### Related Events:\n%s\n\n", events)
	}
	if logs != "" {
		fmt.Fprintf(&userPrompt, "### Container Logs (tail):\n%s\n\n", logs)
	}

	resp, err := s.llm.Complete(ctx, system, userPrompt.String())
	if err != nil {
		return "", fmt.Errorf("troubleshoot: %w", err)
	}
	return resp.Content, nil
}

// DiagnoseLogs analyzes container logs and diagnoses issues.
// filterContext describes any active filters (time range, keyword, span/trace IDs).
func (s *Service) DiagnoseLogs(ctx context.Context, podName, containerName, logs, describe, filterContext string) (string, error) {
	system := k8sExpert + `You are analyzing container logs from a Kubernetes pod to diagnose problems.
Analyze the provided logs carefully for:
1. Error messages and exceptions
2. Stack traces
3. Connection failures (DB, API, DNS)
4. OOM kills or resource exhaustion
5. Crash loops and restart patterns
6. Configuration errors
7. Permission/authentication failures
8. Health check failures

If the user applied keyword, span ID, or trace ID filters, focus your analysis on those
specific entries and their surrounding context. Correlate events sharing the same trace/span ID.
If a time range filter was applied, note any patterns or trends within that window.

Structure your response:

**Summary**: Brief overview of what the logs show.

**Issues Found**: List each issue with severity (Critical/Warning/Info).

**Root Cause Analysis**: What is causing the problems.

**Remediation**: Specific steps to fix each issue.

**Commands**: Any kubectl or other commands to help investigate further.

Be specific — quote exact log lines and timestamps when referencing issues.`

	var userPrompt strings.Builder
	if containerName != "" && containerName != "__all__" {
		fmt.Fprintf(&userPrompt, "Diagnose logs from container \"%s\" in pod \"%s\":\n\n", containerName, podName)
	} else {
		fmt.Fprintf(&userPrompt, "Diagnose logs from all containers in pod \"%s\":\n\n", podName)
	}
	if filterContext != "" {
		fmt.Fprintf(&userPrompt, "### Active Filters:\n%s\n\n", filterContext)
	}
	if describe != "" {
		fmt.Fprintf(&userPrompt, "### Pod Describe Output:\n%s\n\n", describe)
	}
	fmt.Fprintf(&userPrompt, "### Container Logs:\n%s\n", logs)

	resp, err := s.llm.Complete(ctx, system, userPrompt.String())
	if err != nil {
		return "", fmt.Errorf("diagnose logs: %w", err)
	}
	return resp.Content, nil
}

// Optimize suggests resource optimization improvements.
func (s *Service) Optimize(ctx context.Context, yaml string) (string, error) {
	system := k8sExpert + `Analyze the Kubernetes manifest and suggest optimization improvements.

Check for:
1. Resource requests/limits sizing (over-provisioned or under-provisioned)
2. Horizontal pod autoscaling opportunities
3. Pod disruption budget for availability
4. Affinity/anti-affinity rules for HA
5. Topology spread constraints
6. Startup/liveness/readiness probe tuning
7. Rolling update strategy parameters
8. Image size and pull optimization

For each suggestion provide:
- Category: Performance / Cost / Reliability / HA
- Current state → Recommended state
- Impact: High / Medium / Low

End with:
**Optimized YAML**:
(All suggestions applied — raw YAML, no code fences)`

	resp, err := s.llm.Complete(ctx, system, "Optimize this Kubernetes manifest:\n\n"+yaml)
	if err != nil {
		return "", fmt.Errorf("optimize: %w", err)
	}
	return resp.Content, nil
}

// ChatMessage represents a message in the K8s AI chat.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Chat handles free-form K8s questions with cluster context.
func (s *Service) Chat(ctx context.Context, messages []ChatMessage, clusterContext, namespace, currentYAML string) (string, error) {
	system := k8sExpert + fmt.Sprintf("You are assisting a user managing a Kubernetes cluster.\nCurrent context: %s\nCurrent namespace: %s\n",
		clusterContext, namespace)

	if currentYAML != "" {
		system += "\nThe user is currently viewing this resource:\n```yaml\n" + currentYAML + "\n```\n"
	}

	system += "\nAnswer Kubernetes questions concisely. When suggesting YAML changes, output raw YAML without code fences. Be actionable."

	llmMessages := make([]llm.ChatMessage, 0, len(messages)+1)
	llmMessages = append(llmMessages, llm.ChatMessage{Role: "system", Content: system})
	for _, m := range messages {
		llmMessages = append(llmMessages, llm.ChatMessage{Role: m.Role, Content: m.Content})
	}

	resp, err := s.llm.ChatComplete(ctx, llmMessages)
	if err != nil {
		return "", fmt.Errorf("chat: %w", err)
	}
	return resp.Content, nil
}

// cleanYAML removes markdown code fences from LLM output.
func cleanYAML(s string) string {
	s = strings.TrimSpace(s)
	// Remove leading code fence
	for _, prefix := range []string{"```yaml", "```yml", "```"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}
