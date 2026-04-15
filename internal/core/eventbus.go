package core

import (
	"encoding/json"
	"sync"
	"time"
)

// EventType categorizes events flowing through the system.
type EventType string

const (
	EventAgentStarted       EventType = "agent.started"
	EventAgentCompleted     EventType = "agent.completed"
	EventAgentFailed        EventType = "agent.failed"
	EventAgentProgress      EventType = "agent.progress"
	EventAgentKilled        EventType = "agent.killed"
	EventJobQueued          EventType = "job.queued"
	EventJobStarted         EventType = "job.started"
	EventJobCompleted       EventType = "job.completed"
	EventJobFailed          EventType = "job.failed"
	EventInvestigationStart EventType = "investigation.started"
	EventInvestigationDone  EventType = "investigation.completed"
	EventInvestigationFail  EventType = "investigation.failed"
	EventInvestigationKill  EventType = "investigation.killed"
	EventArtifactCreated    EventType = "artifact.created"
	EventSkillExecuted      EventType = "skill.executed"
	EventCredentialAccessed EventType = "credential.accessed"
	EventFlowEdge           EventType = "flow.edge"     // agent-to-agent data flow
	EventTestCaseUpdate     EventType = "testcase.update"
	EventSystemLog          EventType = "system.log"
	// Approval gate events — human-in-the-loop for destructive actions
	EventApprovalRequired   EventType = "approval.required"
	EventApprovalGranted    EventType = "approval.granted"
	EventApprovalRejected   EventType = "approval.rejected"
	// Daemon / scheduler events
	EventDaemonTick         EventType = "daemon.tick"
	EventDaemonTaskFound    EventType = "daemon.task_found"
)

// Event is the unit of information flowing through the EventBus.
type Event struct {
	ID        string                 `json:"id"`
	Type      EventType              `json:"type"`
	Source    string                 `json:"source"`    // agent name or "system"
	Target    string                 `json:"target"`    // target agent or ""
	Timestamp time.Time              `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
}

// JSON returns the event as a JSON byte slice.
func (e *Event) JSON() []byte {
	b, _ := json.Marshal(e)
	return b
}

// EventHandler processes events.
type EventHandler func(event *Event)

// EventBus is a publish-subscribe event system for real-time agent flow tracking.
type EventBus struct {
	mu          sync.RWMutex
	handlers    map[EventType][]EventHandler
	allHandlers []EventHandler
	history     []*Event
	maxHistory  int
}

// NewEventBus creates a new EventBus instance.
func NewEventBus() *EventBus {
	return &EventBus{
		handlers:   make(map[EventType][]EventHandler),
		maxHistory: 10000,
	}
}

// Subscribe registers a handler for a specific event type.
func (eb *EventBus) Subscribe(eventType EventType, handler EventHandler) {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	eb.handlers[eventType] = append(eb.handlers[eventType], handler)
}

// SubscribeAll registers a handler that receives ALL events.
// This is used by the UI to power the real-time flow graph.
func (eb *EventBus) SubscribeAll(handler EventHandler) {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	eb.allHandlers = append(eb.allHandlers, handler)
}

// Publish sends an event to all matching subscribers.
func (eb *EventBus) Publish(event *Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	eb.mu.Lock()
	eb.history = append(eb.history, event)
	if len(eb.history) > eb.maxHistory {
		eb.history = eb.history[len(eb.history)-eb.maxHistory:]
	}
	// Copy handlers to release lock before calling
	specific := make([]EventHandler, len(eb.handlers[event.Type]))
	copy(specific, eb.handlers[event.Type])
	all := make([]EventHandler, len(eb.allHandlers))
	copy(all, eb.allHandlers)
	eb.mu.Unlock()

	for _, h := range specific {
		h(event)
	}
	for _, h := range all {
		h(event)
	}
}

// History returns past events, optionally filtered by type.
func (eb *EventBus) History(eventType EventType, limit int) []*Event {
	eb.mu.RLock()
	defer eb.mu.RUnlock()

	var result []*Event
	for i := len(eb.history) - 1; i >= 0 && len(result) < limit; i-- {
		if eventType == "" || eb.history[i].Type == eventType {
			result = append(result, eb.history[i])
		}
	}
	return result
}

// FlowGraph returns the current agent flow graph derived from events.
func (eb *EventBus) FlowGraph() *FlowGraph {
	eb.mu.RLock()
	defer eb.mu.RUnlock()

	graph := &FlowGraph{
		Nodes: make(map[string]*FlowNode),
		Edges: make([]*FlowEdge, 0),
	}

	for _, event := range eb.history {
		switch event.Type {
		case EventAgentStarted, EventAgentCompleted, EventAgentFailed, EventAgentProgress, EventAgentKilled:
			name := event.Source
			if _, exists := graph.Nodes[name]; !exists {
				graph.Nodes[name] = &FlowNode{
					ID:     name,
					Label:  name,
					Status: string(AgentStatusIdle),
				}
			}
			node := graph.Nodes[name]
			switch event.Type {
			case EventAgentStarted:
				node.Status = string(AgentStatusRunning)
				node.StartedAt = event.Timestamp
			case EventAgentCompleted:
				node.Status = string(AgentStatusSuccess)
				node.CompletedAt = event.Timestamp
			case EventAgentFailed:
				node.Status = string(AgentStatusFailed)
				node.CompletedAt = event.Timestamp
			case EventAgentKilled:
				node.Status = string(AgentStatusKilled)
				node.CompletedAt = event.Timestamp
			case EventAgentProgress:
				if pct, ok := event.Data["progress"].(float64); ok {
					node.Progress = pct
				}
			}
		case EventFlowEdge:
			edge := &FlowEdge{
				Source:    event.Source,
				Target:    event.Target,
				Label:     "",
				Timestamp: event.Timestamp,
			}
			if label, ok := event.Data["label"].(string); ok {
				edge.Label = label
			}
			graph.Edges = append(graph.Edges, edge)
		}
	}

	return graph
}

// FlowGraph represents the real-time agent flow visualization data.
type FlowGraph struct {
	Nodes map[string]*FlowNode `json:"nodes"`
	Edges []*FlowEdge          `json:"edges"`
}

// FlowNode represents an agent in the flow graph.
type FlowNode struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Status      string    `json:"status"`
	Progress    float64   `json:"progress"`
	StartedAt   time.Time `json:"started_at,omitempty"`
	CompletedAt time.Time `json:"completed_at,omitempty"`
}

// FlowEdge represents a data flow between agents.
type FlowEdge struct {
	Source    string    `json:"source"`
	Target    string    `json:"target"`
	Label     string    `json:"label"`
	Timestamp time.Time `json:"timestamp"`
}
