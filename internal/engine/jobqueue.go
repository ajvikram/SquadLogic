package engine

import (
	"container/heap"
	"sync"

	"github.com/squadlogic/squadlogic/internal/core"
)

// JobQueue is a priority-based, thread-safe job queue.
type JobQueue struct {
	mu   sync.Mutex
	cond *sync.Cond
	jobs jobHeap
	closed bool
}

// NewJobQueue creates a new priority job queue.
func NewJobQueue() *JobQueue {
	jq := &JobQueue{}
	jq.cond = sync.NewCond(&jq.mu)
	heap.Init(&jq.jobs)
	return jq
}

// Enqueue adds a job to the queue.
func (jq *JobQueue) Enqueue(job *core.Job) {
	jq.mu.Lock()
	defer jq.mu.Unlock()

	if jq.closed {
		return
	}

	heap.Push(&jq.jobs, job)
	jq.cond.Signal()
}

// Dequeue blocks until a job is available or the queue is closed.
func (jq *JobQueue) Dequeue() (*core.Job, bool) {
	jq.mu.Lock()
	defer jq.mu.Unlock()

	for jq.jobs.Len() == 0 && !jq.closed {
		jq.cond.Wait()
	}

	if jq.closed && jq.jobs.Len() == 0 {
		return nil, false
	}

	return heap.Pop(&jq.jobs).(*core.Job), true
}

// Len returns the current queue size.
func (jq *JobQueue) Len() int {
	jq.mu.Lock()
	defer jq.mu.Unlock()
	return jq.jobs.Len()
}

// Close shuts down the queue, unblocking all waiting Dequeue calls.
func (jq *JobQueue) Close() {
	jq.mu.Lock()
	defer jq.mu.Unlock()
	jq.closed = true
	jq.cond.Broadcast()
}

// jobHeap implements heap.Interface for priority-based scheduling.
type jobHeap []*core.Job

func (h jobHeap) Len() int            { return len(h) }
func (h jobHeap) Less(i, j int) bool   { return h[i].Priority > h[j].Priority } // higher priority first
func (h jobHeap) Swap(i, j int)        { h[i], h[j] = h[j], h[i] }
func (h *jobHeap) Push(x interface{})  { *h = append(*h, x.(*core.Job)) }
func (h *jobHeap) Pop() interface{} {
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return item
}
