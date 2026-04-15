package engine

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// DaemonTask defines a recurring background task.
type DaemonTask struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Agent    string        `json:"agent"`
	TaskType string        `json:"task_type"`
	Params   map[string]interface{} `json:"params"`
	Interval time.Duration `json:"interval"`
	Enabled  bool          `json:"enabled"`
	LastRun  time.Time     `json:"last_run,omitempty"`
	NextRun  time.Time     `json:"next_run,omitempty"`
}

// Daemon is a background scheduler that periodically submits jobs to the
// supervisor. Inspired by proactive agent daemons (Kairos pattern) that
// identify and execute recurring tasks autonomously.
type Daemon struct {
	mu         sync.RWMutex
	supervisor *Supervisor
	eventBus   *core.EventBus
	tasks      map[string]*DaemonTask
	cancel     context.CancelFunc
	running    bool
}

// NewDaemon creates a background daemon scheduler.
func NewDaemon(supervisor *Supervisor, eventBus *core.EventBus) *Daemon {
	return &Daemon{
		supervisor: supervisor,
		eventBus:   eventBus,
		tasks:      make(map[string]*DaemonTask),
	}
}

// RegisterTask adds a recurring task to the daemon.
func (d *Daemon) RegisterTask(task *DaemonTask) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if task.ID == "" {
		task.ID = uuid.New().String()
	}
	task.NextRun = time.Now().Add(task.Interval)
	d.tasks[task.ID] = task
}

// RemoveTask removes a task by ID.
func (d *Daemon) RemoveTask(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.tasks, id)
}

// SetTaskEnabled enables or disables a task.
func (d *Daemon) SetTaskEnabled(id string, enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t, ok := d.tasks[id]; ok {
		t.Enabled = enabled
	}
}

// ListTasks returns all registered daemon tasks.
func (d *Daemon) ListTasks() []*DaemonTask {
	d.mu.RLock()
	defer d.mu.RUnlock()
	result := make([]*DaemonTask, 0, len(d.tasks))
	for _, t := range d.tasks {
		result = append(result, t)
	}
	return result
}

// Start begins the daemon tick loop. Call with a context that cancels on shutdown.
func (d *Daemon) Start(ctx context.Context) {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return
	}
	ctx, d.cancel = context.WithCancel(ctx)
	d.running = true
	d.mu.Unlock()

	go d.loop(ctx)

	d.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventSystemLog,
		Source: "daemon",
		Data:   map[string]interface{}{"message": "background daemon started"},
	})
}

// Stop halts the daemon loop.
func (d *Daemon) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
	d.running = false
}

func (d *Daemon) loop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			d.tick(now)
		}
	}
}

func (d *Daemon) tick(now time.Time) {
	d.mu.Lock()

	d.eventBus.Publish(&core.Event{
		ID:     uuid.New().String(),
		Type:   core.EventDaemonTick,
		Source: "daemon",
		Data:   map[string]interface{}{"task_count": len(d.tasks)},
	})

	// Collect jobs to submit while holding the lock, but submit them after releasing it
	type pendingJob struct {
		job      *core.Job
		taskID   string
		taskName string
		agent    string
	}
	var toSubmit []pendingJob

	for _, task := range d.tasks {
		if !task.Enabled {
			continue
		}
		if now.Before(task.NextRun) {
			continue
		}

		log.Printf("[daemon] executing scheduled task %s (%s/%s)", task.Name, task.Agent, task.TaskType)

		job := &core.Job{
			ID:        uuid.New().String(),
			AgentName: task.Agent,
			TaskType:  task.TaskType,
			Params:    task.Params,
			CreatedAt: now,
			RiskLevel: core.RiskReadOnly, // daemon tasks default to read-only
		}

		task.LastRun = now
		task.NextRun = now.Add(task.Interval)

		toSubmit = append(toSubmit, pendingJob{job: job, taskID: task.ID, taskName: task.Name, agent: task.Agent})
	}
	d.mu.Unlock()

	// Submit jobs and publish events outside the lock
	for _, p := range toSubmit {
		d.supervisor.SubmitJob(p.job)

		d.eventBus.Publish(&core.Event{
			ID:     uuid.New().String(),
			Type:   core.EventDaemonTaskFound,
			Source: "daemon",
			Data: map[string]interface{}{
				"task_id":   p.taskID,
				"task_name": p.taskName,
				"agent":     p.agent,
				"job_id":    p.job.ID,
			},
		})
	}
}
