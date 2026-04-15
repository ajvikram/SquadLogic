package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/squadlogic/squadlogic/internal/core"
)

// AuditEntry represents a single audit log entry.
type AuditEntry struct {
	Timestamp   time.Time              `json:"timestamp"`
	Action      string                 `json:"action"`
	Actor       string                 `json:"actor"` // agent name or user
	Resource    string                 `json:"resource"`
	RiskLevel   string                 `json:"risk_level,omitempty"` // read_only, mutating, destructive
	Details     map[string]interface{} `json:"details,omitempty"`
}

// AuditLog provides append-only logging of security-sensitive operations.
type AuditLog struct {
	mu      sync.Mutex
	logDir  string
	entries []AuditEntry
	eventBus *core.EventBus
}

// NewAuditLog creates a new audit log.
func NewAuditLog(logDir string, eventBus *core.EventBus) (*AuditLog, error) {
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return nil, err
	}
	return &AuditLog{
		logDir:   logDir,
		eventBus: eventBus,
	}, nil
}

// Log records an audit event.
func (al *AuditLog) Log(action, actor, resource string, details map[string]interface{}) {
	al.mu.Lock()
	defer al.mu.Unlock()

	entry := AuditEntry{
		Timestamp: time.Now(),
		Action:    action,
		Actor:     actor,
		Resource:  resource,
		Details:   details,
	}

	al.entries = append(al.entries, entry)

	// Also persist to disk
	al.appendToDisk(entry)
}

// LogWithRisk records an audit event that includes an action risk classification.
func (al *AuditLog) LogWithRisk(action, actor, resource, riskLevel string, details map[string]interface{}) {
	al.mu.Lock()
	defer al.mu.Unlock()

	entry := AuditEntry{
		Timestamp: time.Now(),
		Action:    action,
		Actor:     actor,
		Resource:  resource,
		RiskLevel: riskLevel,
		Details:   details,
	}

	al.entries = append(al.entries, entry)
	al.appendToDisk(entry)
}

// Query returns entries matching the filter.
func (al *AuditLog) Query(actor, action string, since time.Time, limit int) []AuditEntry {
	al.mu.Lock()
	defer al.mu.Unlock()

	var result []AuditEntry
	for i := len(al.entries) - 1; i >= 0 && len(result) < limit; i-- {
		e := al.entries[i]
		if !e.Timestamp.Before(since) {
			if (actor == "" || e.Actor == actor) && (action == "" || e.Action == action) {
				result = append(result, e)
			}
		}
	}
	return result
}

func (al *AuditLog) appendToDisk(entry AuditEntry) {
	filename := filepath.Join(al.logDir, fmt.Sprintf("audit-%s.jsonl", entry.Timestamp.Format("2006-01-02")))
	f, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()

	data, _ := json.Marshal(entry)
	_, _ = fmt.Fprintf(f, "%s\n", data)
}
