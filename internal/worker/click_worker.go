package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// ClickTask represents a single click event to be processed asynchronously.
type ClickTask struct {
	ShortCode string
	ClientIP  string
}

// ClickProcessor defines the interface for processing a click task.
type ClickProcessor interface {
	ProcessClick(ctx context.Context, shortCode, clientIP string) error
}

// ClickWorkerPool processes click events via a fixed pool of goroutines.
// It provides backpressure by dropping tasks when the channel is full.
type ClickWorkerPool struct {
	tasks    chan ClickTask
	workers  int
	capacity int
	proc     ClickProcessor
	wg       sync.WaitGroup
}

// NewClickWorkerPool creates a worker pool with the given number of workers
// and channel capacity. If a task is submitted when the channel is full,
// it is dropped (logged as a warning) to avoid blocking the HTTP handler.
func NewClickWorkerPool(workers int, capacity int, proc ClickProcessor) *ClickWorkerPool {
	return &ClickWorkerPool{
		tasks:    make(chan ClickTask, capacity),
		workers:  workers,
		capacity: capacity,
		proc:     proc,
	}
}

// Start launches the worker goroutines.
func (p *ClickWorkerPool) Start(ctx context.Context) {
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.runWorker(ctx, i)
	}
	slog.Info("click worker pool started", "workers", p.workers, "capacity", p.capacity)
}

// Submit enqueues a click task for processing. If the channel is full,
// the task is dropped to apply backpressure on the hot path.
func (p *ClickWorkerPool) Submit(task ClickTask) {
	select {
	case p.tasks <- task:
	default:
		// Channel is full — drop the task to avoid blocking the HTTP handler.
		// This is intentional backpressure: under extreme load we prefer
		// losing a few analytics events over slowing down redirects.
		slog.Warn("click worker pool channel full, dropping task",
			"short_code", task.ShortCode,
		)
	}
}

// Stop closes the task channel, causing workers to exit after processing
// remaining tasks. It does not wait for workers to finish — call Wait for that.
func (p *ClickWorkerPool) Stop() {
	close(p.tasks)
}

// WaitForDrain blocks until all workers have finished processing queued tasks.
// Call Stop() first to close the task channel, then WaitForDrain() with a timeout.
func (p *ClickWorkerPool) WaitForDrain(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("click worker pool drained successfully")
	case <-ctx.Done():
		slog.Warn("click worker pool drain timeout, some tasks may be lost")
	}
}

func (p *ClickWorkerPool) runWorker(ctx context.Context, id int) {
	defer p.wg.Done()
	slog.Debug("click worker started", "worker_id", id)
	for task := range p.tasks {
		procCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		err := p.proc.ProcessClick(procCtx, task.ShortCode, task.ClientIP)
		cancel()
		if err != nil {
			slog.Warn("click worker failed to process click",
				"worker_id", id,
				"short_code", task.ShortCode,
				"error", err,
			)
		}
	}
	slog.Debug("click worker stopped", "worker_id", id)
}
