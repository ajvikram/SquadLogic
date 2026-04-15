package agents

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// EnvManager handles environment health checks using HTTP probes and kubectl.
type EnvManager struct {
	BaseAgent
}

// NewEnvManager creates an EnvManager agent.
func NewEnvManager(eventBus *core.EventBus, deps *Deps) *EnvManager {
	return &EnvManager{
		BaseAgent: NewBaseAgent(
			"EnvManager",
			"Environment health checks, readiness probes, and service verification",
			[]string{"health_check", "readiness_probe", "service_check", "endpoint_verify"},
			eventBus,
			deps,
		),
	}
}

func (e *EnvManager) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	e.setStatus(core.AgentStatusRunning)
	defer e.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	target, _ := job.Params["target"].(string)
	namespace, _ := job.Params["namespace"].(string)

	if action == "" {
		action = "health_check"
	}

	e.emitProgress(ctx, 0.1, fmt.Sprintf("EnvManager: %s on %s", action, target))

	data := map[string]interface{}{
		"action":    action,
		"target":    target,
		"namespace": namespace,
	}

	switch action {
	case "health_check":
		// Check configured service targets
		targets := e.getTargets(target)
		if len(targets) == 0 && target != "" {
			// Treat target as a direct URL
			targets = []serviceTarget{{Name: "target", URL: target, HealthPath: ""}}
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("no targets configured — set target URLs in Settings > Targets or provide 'target' URL parameter")
		}

		results := make([]map[string]interface{}, 0, len(targets))
		allHealthy := true

		httpClient := security.ProxiedHTTPClient()
		httpClient.Timeout = 10 * time.Second

		for i, t := range targets {
			e.emitProgress(ctx, 0.1+0.8*float64(i)/float64(len(targets)), fmt.Sprintf("Checking: %s", t.Name))

			url := t.URL
			if t.HealthPath != "" {
				url = url + t.HealthPath
			}

			result := map[string]interface{}{
				"name": t.Name,
				"url":  url,
			}

			start := time.Now()
			req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
			resp, err := httpClient.Do(req)
			latency := time.Since(start)

			if err != nil {
				result["healthy"] = false
				result["error"] = err.Error()
				allHealthy = false
			} else {
				bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				result["healthy"] = resp.StatusCode >= 200 && resp.StatusCode < 400
				result["status_code"] = resp.StatusCode
				result["latency_ms"] = latency.Milliseconds()
				result["response_preview"] = string(bodyBytes)
				if resp.StatusCode >= 400 {
					allHealthy = false
				}
			}
			results = append(results, result)
		}

		data["results"] = results
		data["all_healthy"] = allHealthy
		data["checked_count"] = len(results)

	case "k8s_health":
		// Check K8s pods in namespace
		if e.deps.Kubectl == nil || !e.deps.Kubectl.Available() {
			return nil, fmt.Errorf("kubectl not available for k8s_health check")
		}
		if namespace == "" {
			namespace = "default"
		}
		e.emitProgress(ctx, 0.3, fmt.Sprintf("Checking pods in %s", namespace))
		pods, err := e.deps.Kubectl.GetPods(ctx, namespace)
		if err != nil {
			return nil, fmt.Errorf("k8s health check: %w", err)
		}
		healthy := 0
		for _, p := range pods {
			if p.Status == "Running" {
				healthy++
			}
		}
		data["pods"] = pods
		data["pod_count"] = len(pods)
		data["healthy_count"] = healthy
		data["all_healthy"] = healthy == len(pods)

	default:
		return nil, fmt.Errorf("unknown EnvManager action: %s (supported: health_check, k8s_health)", action)
	}

	e.emitProgress(ctx, 1.0, "Environment check complete")
	data["next_agent"] = "TestRunner"

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}

type serviceTarget struct {
	Name       string
	URL        string
	HealthPath string
}

func (e *EnvManager) getTargets(filter string) []serviceTarget {
	if e.deps.Config == nil {
		return nil
	}
	var targets []serviceTarget
	for _, svc := range e.deps.Config.Targets.Services {
		if filter != "" && svc.Name != filter && svc.BaseURL != filter {
			continue
		}
		targets = append(targets, serviceTarget{
			Name:       svc.Name,
			URL:        svc.BaseURL,
			HealthPath: svc.HealthPath,
		})
	}
	return targets
}
