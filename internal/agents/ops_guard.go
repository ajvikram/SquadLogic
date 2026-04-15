package agents

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// OpsGuard monitors Kubernetes clusters for logs, state, and health.
type OpsGuard struct {
	BaseAgent
}

// NewOpsGuard creates an OpsGuard agent.
func NewOpsGuard(eventBus *core.EventBus, deps *Deps) *OpsGuard {
	return &OpsGuard{
		BaseAgent: NewBaseAgent(
			"OpsGuard",
			"Monitors K8s cluster state, logs, and pod health",
			[]string{"k8s_logs", "pod_status", "deployment_health", "event_watch"},
			eventBus,
			deps,
		),
	}
}

func (o *OpsGuard) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	o.setStatus(core.AgentStatusRunning)
	defer o.setStatus(core.AgentStatusIdle)

	namespace, _ := job.Params["namespace"].(string)
	action, _ := job.Params["action"].(string)
	podName, _ := job.Params["pod"].(string)
	container, _ := job.Params["container"].(string)
	tailLines := 100
	if tl, ok := job.Params["tail_lines"].(float64); ok {
		tailLines = int(tl)
	}

	if namespace == "" {
		namespace = "default"
	}
	if action == "" {
		action = "pod_status"
	}

	kr := o.deps.Kubectl
	if kr == nil || !kr.Available() {
		return nil, fmt.Errorf("kubectl not available — configure kubeconfig_path in Settings > Kubernetes")
	}

	o.emitProgress(ctx, 0.1, fmt.Sprintf("Connecting to K8s namespace: %s", namespace))

	data := map[string]interface{}{
		"namespace": namespace,
		"action":    action,
	}

	switch action {
	case "pod_status", "list_pods":
		o.emitProgress(ctx, 0.3, "Listing pods")
		pods, err := kr.GetPods(ctx, namespace)
		if err != nil {
			return nil, fmt.Errorf("get pods: %w", err)
		}
		data["pods"] = pods
		data["pod_count"] = len(pods)

		var unhealthy []string
		for _, p := range pods {
			if p.Status != "Running" && p.Status != "Succeeded" {
				unhealthy = append(unhealthy, fmt.Sprintf("%s (%s)", p.Name, p.Status))
			}
		}
		data["unhealthy"] = unhealthy

	case "logs", "get_logs":
		if podName == "" {
			return nil, fmt.Errorf("OpsGuard 'logs' action requires 'pod' parameter")
		}
		o.emitProgress(ctx, 0.3, fmt.Sprintf("Fetching logs for pod: %s", podName))
		logs, err := kr.GetPodLogs(ctx, namespace, podName, container, tailLines)
		if err != nil {
			return nil, fmt.Errorf("get pod logs: %w", err)
		}
		data["pod"] = podName
		data["logs"] = logs
		data["line_count"] = len(strings.Split(logs, "\n"))

		if o.deps.LLM != nil && o.deps.LLM.Available() {
			o.emitProgress(ctx, 0.6, "Analyzing logs with AI")
			truncatedLogs := logs
			if len(truncatedLogs) > 4000 {
				truncatedLogs = truncatedLogs[len(truncatedLogs)-4000:]
			}
			resp, err := o.deps.LLM.Complete(ctx,
				"You are a Kubernetes operations expert. Analyze these pod logs and identify errors, warnings, and issues. Give a concise summary.",
				fmt.Sprintf("Pod: %s\nNamespace: %s\nLogs:\n%s", podName, namespace, truncatedLogs),
			)
			if err == nil {
				data["ai_analysis"] = resp.Content
			}
		}

	case "events":
		o.emitProgress(ctx, 0.3, "Fetching cluster events")
		events, err := kr.GetEvents(ctx, namespace)
		if err != nil {
			return nil, fmt.Errorf("get events: %w", err)
		}
		data["events"] = events

	case "deployments":
		o.emitProgress(ctx, 0.3, "Listing deployments")
		d, err := kr.GetDeployments(ctx, namespace)
		if err != nil {
			return nil, fmt.Errorf("get deployments: %w", err)
		}
		data["deployments"] = d

	case "services":
		o.emitProgress(ctx, 0.3, "Listing services")
		svcs, err := kr.GetServices(ctx, namespace)
		if err != nil {
			return nil, fmt.Errorf("get services: %w", err)
		}
		data["services"] = svcs

	case "describe_pod":
		if podName == "" {
			return nil, fmt.Errorf("OpsGuard 'describe_pod' action requires 'pod' parameter")
		}
		o.emitProgress(ctx, 0.3, fmt.Sprintf("Describing pod: %s", podName))
		desc, err := kr.DescribePod(ctx, namespace, podName)
		if err != nil {
			return nil, fmt.Errorf("describe pod: %w", err)
		}
		data["description"] = desc

	default:
		return nil, fmt.Errorf("unknown OpsGuard action: %s (supported: pod_status, logs, events, deployments, services, describe_pod)", action)
	}

	o.emitProgress(ctx, 1.0, "K8s operation complete")
	data["next_agent"] = "MetricsCollector"

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}
