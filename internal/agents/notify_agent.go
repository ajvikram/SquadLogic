package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// NotifyAgent sends investigation/workflow results to Slack, Teams, or custom webhooks.
type NotifyAgent struct {
	BaseAgent
}

// NewNotifyAgent creates a NotifyAgent.
func NewNotifyAgent(eventBus *core.EventBus, deps *Deps) *NotifyAgent {
	return &NotifyAgent{
		BaseAgent: NewBaseAgent(
			"NotifyAgent",
			"Send investigation results and alerts to Slack, Teams, email, or generic webhooks",
			[]string{"slack_notify", "teams_notify", "webhook_notify", "pagerduty_alert"},
			eventBus,
			deps,
		),
	}
}

func (n *NotifyAgent) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	n.setStatus(core.AgentStatusRunning)
	defer n.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	webhookURL, _ := job.Params["webhook_url"].(string)
	title, _ := job.Params["title"].(string)
	message, _ := job.Params["message"].(string)
	status, _ := job.Params["status"].(string)
	channel, _ := job.Params["channel"].(string)
	severity, _ := job.Params["severity"].(string)

	if action == "" {
		action = "webhook_notify"
	}
	if title == "" {
		title = "SquadLogic Notification"
	}

	// Resolve webhook URL from config if not provided
	if webhookURL == "" && n.deps.Config != nil {
		webhookURL = n.deps.Config.Notifications.WebhookURL
	}

	n.emitProgress(ctx, 0.2, fmt.Sprintf("NotifyAgent: %s → %s", action, title))

	data := map[string]interface{}{
		"action":  action,
		"title":   title,
		"message": message,
	}

	var err error
	switch action {
	case "slack_notify":
		err = n.sendSlack(ctx, webhookURL, title, message, status, channel)
	case "teams_notify":
		err = n.sendTeams(ctx, webhookURL, title, message, status)
	case "pagerduty_alert":
		routingKey, _ := job.Params["routing_key"].(string)
		err = n.sendPagerDuty(ctx, routingKey, title, message, severity)
	case "webhook_notify":
		err = n.sendGenericWebhook(ctx, webhookURL, title, message, status, job.Params)
	}

	if err != nil {
		data["error"] = err.Error()
		return &core.Result{
			ID:          uuid.New().String(),
			JobID:       job.ID,
			AgentName:   n.name,
			Status:      core.AgentStatusFailed,
			Data:        data,
			CompletedAt: time.Now(),
		}, nil
	}

	data["delivered"] = true
	n.emitProgress(ctx, 1.0, "NotifyAgent: delivered")

	return &core.Result{
		ID:          uuid.New().String(),
		JobID:       job.ID,
		AgentName:   n.name,
		Status:      core.AgentStatusSuccess,
		Data:        data,
		CompletedAt: time.Now(),
	}, nil
}

func (n *NotifyAgent) httpClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func (n *NotifyAgent) sendSlack(ctx context.Context, webhookURL, title, message, status, channel string) error {
	if webhookURL == "" {
		return fmt.Errorf("slack webhook URL not configured")
	}

	color := "#36a64f" // green
	if status == "failed" {
		color = "#ff0000"
	} else if status == "warning" {
		color = "#ffcc00"
	}

	payload := map[string]interface{}{
		"attachments": []map[string]interface{}{
			{
				"color":  color,
				"title":  title,
				"text":   message,
				"footer": "SquadLogic",
				"ts":     time.Now().Unix(),
			},
		},
	}
	if channel != "" {
		payload["channel"] = channel
	}
	return n.postJSON(ctx, webhookURL, payload)
}

func (n *NotifyAgent) sendTeams(ctx context.Context, webhookURL, title, message, status string) error {
	if webhookURL == "" {
		return fmt.Errorf("teams webhook URL not configured")
	}

	themeColor := "00FF00"
	if status == "failed" {
		themeColor = "FF0000"
	} else if status == "warning" {
		themeColor = "FFCC00"
	}

	payload := map[string]interface{}{
		"@type":      "MessageCard",
		"@context":   "http://schema.org/extensions",
		"themeColor": themeColor,
		"summary":    title,
		"sections": []map[string]interface{}{
			{
				"activityTitle": title,
				"text":          message,
			},
		},
	}
	return n.postJSON(ctx, webhookURL, payload)
}

func (n *NotifyAgent) sendPagerDuty(ctx context.Context, routingKey, title, message, severity string) error {
	if routingKey == "" {
		return fmt.Errorf("pagerduty routing key not configured")
	}
	if severity == "" {
		severity = "warning"
	}
	// Validate severity
	validSeverities := map[string]bool{"critical": true, "error": true, "warning": true, "info": true}
	if !validSeverities[strings.ToLower(severity)] {
		severity = "warning"
	}

	payload := map[string]interface{}{
		"routing_key":  routingKey,
		"event_action": "trigger",
		"payload": map[string]interface{}{
			"summary":  title + ": " + message,
			"severity": severity,
			"source":   "squadlogic",
		},
	}
	return n.postJSON(ctx, "https://events.pagerduty.com/v2/enqueue", payload)
}

func (n *NotifyAgent) sendGenericWebhook(ctx context.Context, webhookURL, title, message, status string, extra map[string]interface{}) error {
	if webhookURL == "" {
		return fmt.Errorf("webhook URL not configured")
	}
	payload := map[string]interface{}{
		"title":     title,
		"message":   message,
		"status":    status,
		"timestamp": time.Now().Format(time.RFC3339),
		"source":    "squadlogic",
	}
	// Merge extra params (skip internal ones)
	skip := map[string]bool{"action": true, "webhook_url": true, "title": true, "message": true, "status": true, "channel": true, "routing_key": true, "severity": true}
	for k, v := range extra {
		if !skip[k] {
			payload[k] = v
		}
	}
	return n.postJSON(ctx, webhookURL, payload)
}

func (n *NotifyAgent) postJSON(ctx context.Context, url string, payload interface{}) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("send webhook: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
