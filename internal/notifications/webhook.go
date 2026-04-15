package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// Config holds notification settings.
type Config struct {
	WebhookURL  string `json:"webhook_url,omitempty"`  // Slack/Teams/generic incoming webhook
	WebhookType string `json:"webhook_type,omitempty"` // "slack", "teams", "generic" (default: generic)
	Enabled     bool   `json:"enabled"`
}

// Notifier dispatches notifications on investigation/workflow completion.
type Notifier struct {
	cfg    Config
	client *http.Client
}

// NewNotifier creates a notifier from config.
func NewNotifier(cfg Config) *Notifier {
	return &Notifier{
		cfg: cfg,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// SetConfig updates the notifier configuration at runtime.
func (n *Notifier) SetConfig(cfg Config) {
	n.cfg = cfg
}

// Payload is the notification data sent.
type Payload struct {
	EventType  string                 `json:"event_type"`  // "investigation.completed", "workflow.completed", etc.
	Title      string                 `json:"title"`
	Status     string                 `json:"status"`
	DurationMs int64                  `json:"duration_ms,omitempty"`
	Details    map[string]interface{} `json:"details,omitempty"`
	Timestamp  time.Time              `json:"timestamp"`
}

// Send dispatches a notification if enabled and configured.
func (n *Notifier) Send(ctx context.Context, p Payload) {
	if !n.cfg.Enabled || n.cfg.WebhookURL == "" {
		return
	}
	go n.dispatch(ctx, p)
}

func (n *Notifier) dispatch(ctx context.Context, p Payload) {
	p.Timestamp = time.Now()

	var body []byte
	var err error

	switch n.cfg.WebhookType {
	case "slack":
		body, err = json.Marshal(n.slackPayload(p))
	case "teams":
		body, err = json.Marshal(n.teamsPayload(p))
	default:
		body, err = json.Marshal(p)
	}
	if err != nil {
		log.Printf("[notifications] marshal error: %v", err)
		return
	}

	req, err := http.NewRequestWithContext(ctx, "POST", n.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		log.Printf("[notifications] request error: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		log.Printf("[notifications] webhook send failed: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		log.Printf("[notifications] webhook returned %d", resp.StatusCode)
	}
}

func (n *Notifier) slackPayload(p Payload) map[string]interface{} {
	icon := "✅"
	if p.Status == "failed" {
		icon = "❌"
	}
	text := fmt.Sprintf("%s *%s* — %s `%s`", icon, p.Title, p.EventType, p.Status)
	if p.DurationMs > 0 {
		text += fmt.Sprintf(" (%dms)", p.DurationMs)
	}
	return map[string]interface{}{
		"text": text,
	}
}

func (n *Notifier) teamsPayload(p Payload) map[string]interface{} {
	icon := "✅"
	color := "00FF00"
	if p.Status == "failed" {
		icon = "❌"
		color = "FF0000"
	}
	return map[string]interface{}{
		"@type":      "MessageCard",
		"themeColor": color,
		"summary":    fmt.Sprintf("%s %s", icon, p.Title),
		"sections": []map[string]interface{}{
			{
				"activityTitle": fmt.Sprintf("%s %s", icon, p.Title),
				"facts": []map[string]string{
					{"name": "Event", "value": p.EventType},
					{"name": "Status", "value": p.Status},
				},
			},
		},
	}
}
