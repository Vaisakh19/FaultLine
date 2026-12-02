package main

import ( 
	"errors"
	"sync"
	"sort"
)

var (
	ErrNilWorker       = errors.New("worker cannot be nil")
	ErrEmptyWorkerID   = errors.New("worker ID cannot be empty")
	ErrDuplicateWorker = errors.New("worker already registered")
	ErrWorkerNotFound  = errors.New("worker not found")
	ErrNoAvailableWorker = errors.New("no worker has available capacity")
	ErrWorkerHasActiveJobs = errors.New("worker has active jobs")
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
	mu      sync.Mutex
	workers map[string]*Worker
}

func NewWorkerRegistry() *WorkerRegistry {
	return &WorkerRegistry{
		workers: make(map[string]*Worker),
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