package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const maxJobEvents = 200

type JobManager struct {
	mu     sync.RWMutex
	jobs   map[string]*Job
	nextID atomic.Int64
}

type Job struct {
	mu          sync.RWMutex
	id          string
	kind        string
	status      string
	message     string
	createdAt   time.Time
	startedAt   *time.Time
	finishedAt  *time.Time
	cancel      context.CancelFunc
	total       int
	completed   int
	success     int
	failed      int
	skipped     int
	deleteRes   []DeleteResult
	testRes     []AccountTestResult
	events      []JobEvent
	subscribers map[chan JobEvent]struct{}
	nextSeq     int64
}

func NewJobManager() *JobManager {
	return &JobManager{jobs: make(map[string]*Job)}
}

func (m *JobManager) Create(kind string) *Job {
	id := fmt.Sprintf("job-%06d", m.nextID.Add(1))
	now := time.Now()
	job := &Job{
		id:          id,
		kind:        kind,
		status:      "pending",
		createdAt:   now,
		subscribers: make(map[chan JobEvent]struct{}),
	}
	m.mu.Lock()
	m.jobs[id] = job
	m.mu.Unlock()
	job.publish("created", "Job created.", nil)
	return job
}

func (m *JobManager) Get(id string) (*Job, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[id]
	return job, ok
}

func (m *JobManager) List() []JobSnapshot {
	m.mu.RLock()
	jobs := make([]*Job, 0, len(m.jobs))
	for _, job := range m.jobs {
		jobs = append(jobs, job)
	}
	m.mu.RUnlock()

	snapshots := make([]JobSnapshot, 0, len(jobs))
	for _, job := range jobs {
		snapshots = append(snapshots, job.Snapshot())
	}
	return snapshots
}

func (j *Job) ID() string {
	return j.id
}

func (j *Job) Snapshot() JobSnapshot {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return JobSnapshot{
		ID:            j.id,
		Kind:          j.kind,
		Status:        j.status,
		Message:       j.message,
		CreatedAt:     j.createdAt,
		StartedAt:     j.startedAt,
		FinishedAt:    j.finishedAt,
		Total:         j.total,
		Completed:     j.completed,
		Success:       j.success,
		Failed:        j.failed,
		Skipped:       j.skipped,
		DeleteResults: append([]DeleteResult(nil), j.deleteRes...),
		TestResults:   append([]AccountTestResult(nil), j.testRes...),
	}
}

func (j *Job) EventsSince(afterSeq int64) []JobEvent {
	j.mu.RLock()
	defer j.mu.RUnlock()
	result := make([]JobEvent, 0, len(j.events))
	for _, event := range j.events {
		if event.Seq > afterSeq {
			result = append(result, event)
		}
	}
	return result
}

func (j *Job) Subscribe() (<-chan JobEvent, func()) {
	ch := make(chan JobEvent, 32)
	j.mu.Lock()
	j.subscribers[ch] = struct{}{}
	j.mu.Unlock()
	cancel := func() {
		j.mu.Lock()
		if _, ok := j.subscribers[ch]; ok {
			delete(j.subscribers, ch)
			close(ch)
		}
		j.mu.Unlock()
	}
	return ch, cancel
}

func (j *Job) Start(ctx context.Context, run func(context.Context, *Job)) {
	jobCtx, cancel := context.WithCancel(ctx)
	now := time.Now()
	j.mu.Lock()
	j.cancel = cancel
	j.status = "running"
	j.startedAt = &now
	j.mu.Unlock()
	j.publish("started", "Job started.", nil)
	go run(jobCtx, j)
}

func (j *Job) Cancel() bool {
	j.mu.RLock()
	cancel := j.cancel
	status := j.status
	j.mu.RUnlock()
	if cancel == nil || status == "succeeded" || status == "failed" || status == "canceled" {
		return false
	}
	cancel()
	return true
}

func (j *Job) SetTotal(total int) {
	j.mu.Lock()
	j.total = total
	j.mu.Unlock()
	j.publish("progress", "Job total updated.", map[string]int{"total": total})
}

func (j *Job) AddDeleteResult(result DeleteResult) {
	j.mu.Lock()
	j.deleteRes = append(j.deleteRes, result)
	j.completed++
	if result.Result == "deleted" {
		j.success++
	} else if result.Result == "failed" {
		j.failed++
	}
	j.mu.Unlock()
	j.publish("delete_result", "Delete result received.", result)
}

func (j *Job) AddTestResult(result AccountTestResult) {
	j.mu.Lock()
	j.testRes = append(j.testRes, result)
	j.completed++
	switch result.Result {
	case "passed":
		j.success++
	case "failed":
		j.failed++
	case "skipped":
		j.skipped++
	}
	j.mu.Unlock()
	j.publish("test_result", "Test result received.", result)
}

func (j *Job) SetMessage(message string) {
	j.mu.Lock()
	j.message = message
	j.mu.Unlock()
	j.publish("message", message, nil)
}

func (j *Job) Complete(status string, message string) {
	if status == "" {
		status = "succeeded"
	}
	now := time.Now()
	j.mu.Lock()
	j.status = status
	j.message = message
	j.finishedAt = &now
	j.cancel = nil
	j.mu.Unlock()
	j.publish("completed", message, nil)
}

func (j *Job) publish(eventType, message string, data any) {
	snapshot := j.Snapshot()
	j.mu.Lock()
	j.nextSeq++
	event := JobEvent{
		Seq:       j.nextSeq,
		Type:      eventType,
		Timestamp: time.Now(),
		Message:   message,
		Snapshot:  snapshot,
		Data:      data,
	}
	j.events = append(j.events, event)
	if len(j.events) > maxJobEvents {
		j.events = append([]JobEvent(nil), j.events[len(j.events)-maxJobEvents:]...)
	}
	subscribers := make([]chan JobEvent, 0, len(j.subscribers))
	for ch := range j.subscribers {
		subscribers = append(subscribers, ch)
	}
	j.mu.Unlock()

	for _, ch := range subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

func encodeSSEEvent(event JobEvent) ([]byte, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	return []byte("data: " + string(payload) + "\n\n"), nil
}

func runCleanupJob(ctx context.Context, job *Job, client *Client, opts cleanupOptions) {
	result, err := RunCleanupErrors(ctx, client, opts, OperationHooks{
		OnCleanupListed: func(accounts []Account) {
			job.SetTotal(len(accounts))
			job.SetMessage(fmt.Sprintf("Matched %d error accounts.", len(accounts)))
		},
		OnDeleteResult: job.AddDeleteResult,
		OnMessage:      job.SetMessage,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			job.Complete("canceled", "Cleanup canceled.")
			return
		}
		job.Complete("failed", err.Error())
		return
	}
	if result.DryRun {
		job.Complete("succeeded", fmt.Sprintf("Dry run matched %d error accounts.", result.Matched))
		return
	}
	status := "succeeded"
	message := fmt.Sprintf("Cleanup finished. deleted=%d failed=%d", result.Deleted, result.Failed)
	if result.Failed > 0 {
		status = "failed"
	}
	job.Complete(status, message)
}

func runTestJob(ctx context.Context, job *Job, client *Client, opts testOptions) {
	result, err := RunTestActive(ctx, client, opts, OperationHooks{
		OnTestListed: func(accounts []Account) {
			job.SetTotal(len(accounts))
			job.SetMessage(fmt.Sprintf("Matched %d active accounts.", len(accounts)))
		},
		OnBatchStart: func(batchIndex, totalBatches, batchSize int) {
			job.SetMessage(fmt.Sprintf("Running batch %d/%d with %d accounts.", batchIndex, totalBatches, batchSize))
		},
		OnTestResult: job.AddTestResult,
		OnMessage:    job.SetMessage,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			job.Complete("canceled", "Batch test canceled.")
			return
		}
		job.Complete("failed", err.Error())
		return
	}
	if result.DryRun {
		job.Complete("succeeded", fmt.Sprintf("Dry run matched %d active accounts.", result.Matched))
		return
	}
	status := "succeeded"
	message := fmt.Sprintf("Batch test finished. passed=%d failed=%d skipped=%d", result.Passed, result.Failed, result.Skipped)
	if result.Failed > 0 {
		status = "failed"
	}
	job.Complete(status, message)
}
