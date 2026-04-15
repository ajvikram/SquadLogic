package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// MetricsCollector collects and correlates infrastructure/application metrics.
type MetricsCollector struct {
	BaseAgent
}

// NewMetricsCollector creates a MetricsCollector agent.
func NewMetricsCollector(eventBus *core.EventBus, deps *Deps) *MetricsCollector {
	return &MetricsCollector{
		BaseAgent: NewBaseAgent(
			"MetricsCollector",
			"Collects Prometheus/Grafana metrics around failure windows",
			[]string{"prometheus_query", "grafana_dashboard", "metric_correlate", "metric_snapshot"},
			eventBus,
			deps,
		),
	}
}

func (m *MetricsCollector) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	m.setStatus(core.AgentStatusRunning)
	defer m.setStatus(core.AgentStatusIdle)

	query, _ := job.Params["query"].(string)
	timeRange, _ := job.Params["time_range"].(string)
	step, _ := job.Params["step"].(string)
	action, _ := job.Params["action"].(string)

	if timeRange == "" {
		timeRange = "15m"
	}
	if step == "" {
		step = "30s"
	}
	if action == "" {
		action = "query"
	}

	promURL := ""
	if m.deps.Config != nil {
		promURL = m.deps.Config.Prometheus.URL
	}
	if promURL == "" {
		return nil, fmt.Errorf("Prometheus URL not configured — set it in Settings > Integrations")
	}

	m.emitProgress(ctx, 0.1, fmt.Sprintf("Querying Prometheus: %s (range: %s)", query, timeRange))

	httpClient := security.ProxiedHTTPClient()
	httpClient.Timeout = 30 * time.Second

	data := map[string]interface{}{
		"action":     action,
		"query":      query,
		"time_range": timeRange,
	}

	switch action {
	case "query":
		if query == "" {
			return nil, fmt.Errorf("MetricsCollector 'query' action requires 'query' parameter (PromQL)")
		}
		m.emitProgress(ctx, 0.3, "Executing instant query")
		result, err := m.promQuery(ctx, httpClient, promURL, "/api/v1/query", query, "")
		if err != nil {
			return nil, err
		}
		data["result"] = result

	case "query_range":
		if query == "" {
			return nil, fmt.Errorf("MetricsCollector 'query_range' action requires 'query' parameter (PromQL)")
		}
		m.emitProgress(ctx, 0.3, "Executing range query")

		now := time.Now()
		dur, err := time.ParseDuration(timeRange)
		if err != nil {
			dur = 15 * time.Minute
		}
		start := now.Add(-dur)

		params := url.Values{
			"query": {query},
			"start": {fmt.Sprintf("%d", start.Unix())},
			"end":   {fmt.Sprintf("%d", now.Unix())},
			"step":  {step},
		}
		reqURL := fmt.Sprintf("%s/api/v1/query_range?%s", promURL, params.Encode())

		req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("prometheus request: %w", err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		var promResp map[string]interface{}
		json.Unmarshal(body, &promResp)
		data["result"] = promResp
		data["data_points"] = countDataPoints(promResp)

	case "targets":
		m.emitProgress(ctx, 0.3, "Fetching scrape targets")
		req, err := http.NewRequestWithContext(ctx, "GET", promURL+"/api/v1/targets", nil)
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("prometheus targets: %w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		var targetsResp map[string]interface{}
		json.Unmarshal(body, &targetsResp)
		data["targets"] = targetsResp

	default:
		return nil, fmt.Errorf("unknown MetricsCollector action: %s (supported: query, query_range, targets)", action)
	}

	m.emitProgress(ctx, 1.0, "Metrics collection complete")
	data["next_agent"] = "TaskMaster"

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}

func (m *MetricsCollector) promQuery(ctx context.Context, client *http.Client, baseURL, path, query, ts string) (map[string]interface{}, error) {
	params := url.Values{"query": {query}}
	if ts != "" {
		params.Set("time", ts)
	}

	reqURL := fmt.Sprintf("%s%s?%s", baseURL, path, params.Encode())
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus query: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	var result map[string]interface{}
	json.Unmarshal(body, &result)
	return result, nil
}

func countDataPoints(resp map[string]interface{}) int {
	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		return 0
	}
	results, ok := data["result"].([]interface{})
	if !ok {
		return 0
	}
	count := 0
	for _, r := range results {
		rm, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		if values, ok := rm["values"].([]interface{}); ok {
			count += len(values)
		} else if _, ok := rm["value"]; ok {
			count++
		}
	}
	return count
}
