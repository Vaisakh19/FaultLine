package main

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrNilWorker           = errors.New("worker cannot be nil")
	ErrEmptyWorkerID       = errors.New("worker ID cannot be empty")
	ErrDuplicateWorker     = errors.New("worker already registered")
	ErrWorkerNotFound      = errors.New("worker not found")
	ErrNoAvailableWorker   = errors.New("no worker has available capacity")
	ErrWorkerHasActiveJobs = errors.New("worker has active jobs")
	ErrInvalidJobID        = errors.New("job ID must be positive")
	ErrJobAlreadyTracked   = errors.New("job assignment already exists")
	ErrJobNotTracked       = errors.New("job assignment not found")
)

type workerCandidate struct {
	worker *Worker
	slots  int
}

func acquireCandidate(candidates []workerCandidate) (*Worker, error) {
	for _, candidate := range candidates {
		err := candidate.worker.TryAcquireSlot()

		if errors.Is(err, ErrWorkerAtCapacity) {
			continue
		}

		if err != nil {
			return nil, err
		}

		return candidate.worker, nil
	}

	return nil, ErrNoAvailableWorker
}

type WorkerRegistry struct {
    mu          sync.Mutex
    workers     map[string]*Worker
    assignments map[int]string
}

func NewWorkerRegistry() *WorkerRegistry {
    return &WorkerRegistry{
        workers:     make(map[string]*Worker),
        assignments: make(map[int]string),
    }
}

func (r *WorkerRegistry) Register(worker *Worker) error {
	if worker == nil {
		return ErrNilWorker
	}

	if worker.ID == "" {
		return ErrEmptyWorkerID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.workers[worker.ID]; exists {
		return ErrDuplicateWorker
	}

	r.workers[worker.ID] = worker
	return nil
}

func (r *WorkerRegistry) Get(id string) (*Worker, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	worker, exists := r.workers[id]
	return worker, exists
}

func (r *WorkerRegistry) Unregister(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	worker, exists := r.workers[id]
	if !exists {
		return ErrWorkerNotFound
	}

	if worker.HasActiveJobs() {
		return ErrWorkerHasActiveJobs
	}

	delete(r.workers, id)
	return nil
}
func (r *WorkerRegistry) AcquireAvailableWorker() (*Worker, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var candidates []workerCandidate

	for _, worker := range r.workers {
		slots := worker.AvailableSlots()

		if slots > 0 {
			candidates = append(candidates, workerCandidate{
				worker: worker,
				slots:  slots,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].slots == candidates[j].slots {
			return candidates[i].worker.ID < candidates[j].worker.ID
		}

		return candidates[i].slots > candidates[j].slots
	})

	return acquireCandidate(candidates)
}
func (r *WorkerRegistry) ReleaseWorkerSlot(id string) error {
	worker, exists := r.Get(id)
	if !exists {
		return ErrWorkerNotFound
	}

	return worker.ReleaseSlot()
}
func (r *WorkerRegistry) RecordJobAssignment(jobID int, workerID string) error {
    if jobID <= 0 {
        return ErrInvalidJobID
    }

    if workerID == "" {
        return ErrEmptyWorkerID
    }

    r.mu.Lock()
    defer r.mu.Unlock()

    if _, exists := r.workers[workerID]; !exists {
        return ErrWorkerNotFound
    }

    if _, exists := r.assignments[jobID]; exists {
        return ErrJobAlreadyTracked
    }

    r.assignments[jobID] = workerID
    return nil
}
func (r *WorkerRegistry) CompleteJob(jobID int) error {
    if jobID <= 0 {
        return ErrInvalidJobID
    }

    r.mu.Lock()
    defer r.mu.Unlock()

    workerID, exists := r.assignments[jobID]
    if !exists {
        return ErrJobNotTracked
    }

    worker, exists := r.workers[workerID]
    if !exists {
        return ErrWorkerNotFound
    }

    if err := worker.ReleaseSlot(); err != nil {
        return err
    }

    delete(r.assignments, jobID)
    return nil
}