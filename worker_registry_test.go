package main

import (
	"errors"
	"testing"
	"sync"
	"sync/atomic"
)

func TestRegisterWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	worker := &Worker{
		ID:       "worker-01",
		Capacity: 4,
	}

	registry.Register(worker)

	got, exists := registry.Get("worker-01")

	if !exists {
		t.Fatal("expected worker to be registered")
	}

	if got.ID != worker.ID {
		t.Errorf("expected worker ID %s, got %s", worker.ID, got.ID)
	}
}

func TestGetNonexistentWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	_, exists := registry.Get("worker-99")

	if exists {
		t.Error("expected worker not to exist")
	}
}
func TestUnregisterWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	worker := &Worker{
		ID:       "worker-01",
		Capacity: 4,
	}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}

	if err := registry.Unregister("worker-01"); err != nil {
		t.Fatal(err)
	}

	_, exists := registry.Get("worker-01")

	if exists {
		t.Error("expected worker to be removed")
	}
}

func TestUnregisterNonexistentWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	err := registry.Unregister("worker-99")

	if !errors.Is(err, ErrWorkerNotFound) {
		t.Errorf("expected ErrWorkerNotFound, got %v", err)
	}

}
func TestAcquireAvailableWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	worker1 := &Worker{ID: "worker-01", Capacity: 4, ActiveJobs: 3}
	worker2 := &Worker{ID: "worker-02", Capacity: 5, ActiveJobs: 2}
	worker3 := &Worker{ID: "worker-03", Capacity: 2, ActiveJobs: 2}

	registry.Register(worker1)
	registry.Register(worker2)
	registry.Register(worker3)

	selected, err := registry.AcquireAvailableWorker()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if selected.ID != "worker-02" {
		t.Errorf("expected worker-02, got %s", selected.ID)
	}
}
func TestAcquireAvailableWorkerReservesSlot(t *testing.T) {
	registry := NewWorkerRegistry()

	worker := &Worker{
		ID:       "worker-01",
		Capacity: 3,
	}

	registry.Register(worker)

	_, err := registry.AcquireAvailableWorker()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if worker.ActiveJobs != 1 {
		t.Errorf("expected 1 active job, got %d", worker.ActiveJobs)
	}
}
func TestAcquireAvailableWorkerNoCapacity(t *testing.T) {
	registry := NewWorkerRegistry()

	worker := &Worker{
		ID:         "worker-01",
		Capacity:   2,
		ActiveJobs: 2,
	}

	registry.Register(worker)

	_, err := registry.AcquireAvailableWorker()

	if !errors.Is(err, ErrNoAvailableWorker) {
		t.Errorf("expected ErrNoAvailableWorker, got %v", err)
	}
}
func TestConcurrentAcquireAvailableWorker(t *testing.T) {
    registry := NewWorkerRegistry()

    worker := &Worker{
        ID:       "worker-01",
        Capacity: 5,
    }

    if err := registry.Register(worker); err != nil {
        t.Fatalf("failed to register worker: %v", err)
    }

    const attempts = 10

    var wg sync.WaitGroup
    var successCount atomic.Int32

    for i := 0; i < attempts; i++ {
        wg.Add(1)

        go func() {
            defer wg.Done()

            _, err := registry.AcquireAvailableWorker()
            if err == nil {
                successCount.Add(1)
            }
        }()
    }

    wg.Wait()

    if got := successCount.Load(); got != 5 {
        t.Errorf("expected 5 successful acquisitions, got %d", got)
    }

    if worker.ActiveJobs != 5 {
        t.Errorf("expected 5 active jobs, got %d", worker.ActiveJobs)
    }
}
func TestReleaseWorkerSlot(t *testing.T) {
    registry := NewWorkerRegistry()

    worker := &Worker{
        ID:         "worker-01",
        Capacity:   3,
        ActiveJobs: 2,
    }

    if err := registry.Register(worker); err != nil {
        t.Fatalf("registration failed: %v", err)
    }

    if err := registry.ReleaseWorkerSlot("worker-01"); err != nil {
        t.Fatalf("unexpected error: %v", err)
    }

    if worker.ActiveJobs != 1 {
        t.Errorf("expected 1 active job, got %d", worker.ActiveJobs)
    }
}
func TestReleaseWorkerSlotNotFound(t *testing.T) {
    registry := NewWorkerRegistry()

    err := registry.ReleaseWorkerSlot("unknown-worker")

    if !errors.Is(err, ErrWorkerNotFound) {
        t.Errorf("expected ErrWorkerNotFound, got %v", err)
    }
}
func TestReleaseWorkerSlotNoActiveJobs(t *testing.T) {
    registry := NewWorkerRegistry()

    worker := &Worker{
        ID:       "worker-01",
        Capacity: 3,
    }

    if err := registry.Register(worker); err != nil {
        t.Fatalf("registration failed: %v", err)
    }

    err := registry.ReleaseWorkerSlot("worker-01")

    if !errors.Is(err, ErrNoActiveJobs) {
        t.Errorf("expected ErrNoActiveJobs, got %v", err)
    }
}
func TestAcquireAvailableWorkerFallsBackWhenCandidateIsFull(t *testing.T) {
    workerA := &Worker{ID: "worker-A", Capacity: 1}
    workerB := &Worker{ID: "worker-B", Capacity: 2}

    candidates := []workerCandidate{
        {worker: workerA, slots: 1},
        {worker: workerB, slots: 2},
    }

    // Simulate worker A becoming full after candidate selection.
    if err := workerA.TryAcquireSlot(); err != nil {
        t.Fatal(err)
    }

    selected, err := acquireCandidate(candidates)
    if err != nil {
        t.Fatalf("expected fallback to worker B, got: %v", err)
    }

    if selected.ID != "worker-B" {
        t.Fatalf("expected worker-B, got %s", selected.ID)
    }

    if workerB.ActiveJobs != 1 {
        t.Errorf("expected worker B ActiveJobs = 1, got %d", workerB.ActiveJobs)
    }
}
func TestUnregisterWorkerWithActiveJobs(t *testing.T) {
    registry := NewWorkerRegistry()

    worker := &Worker{
        ID:       "worker-1",
        Capacity: 3,
    }

    if err := registry.Register(worker); err != nil {
        t.Fatal(err)
    }

    if err := worker.TryAcquireSlot(); err != nil {
        t.Fatal(err)
    }

    err := registry.Unregister("worker-1")

    if !errors.Is(err, ErrWorkerHasActiveJobs) {
        t.Fatalf("expected ErrWorkerHasActiveJobs, got %v", err)
    }

    if _, exists := registry.Get("worker-1"); !exists {
        t.Fatal("worker should remain registered")
    }
}

func TestRecordJobAssignment(t *testing.T) {
	registry := NewWorkerRegistry()
	worker := &Worker{ID: "worker-01", Capacity: 2}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}

	if err := worker.TryAcquireSlot(); err != nil {
		t.Fatal(err)
	}

	if err := registry.RecordJobAssignment(1, "worker-01"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRecordDuplicateJobAssignment(t *testing.T) {
	registry := NewWorkerRegistry()
	worker := &Worker{ID: "worker-01", Capacity: 2}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}
	if err := worker.TryAcquireSlot(); err != nil {
		t.Fatal(err)
	}
	if err := registry.RecordJobAssignment(1, "worker-01"); err != nil {
		t.Fatal(err)
	}

	err := registry.RecordJobAssignment(1, "worker-01")
	if !errors.Is(err, ErrJobAlreadyTracked) {
		t.Errorf("expected ErrJobAlreadyTracked, got %v", err)
	}
}

func TestRecordAssignmentForUnknownWorker(t *testing.T) {
	registry := NewWorkerRegistry()

	err := registry.RecordJobAssignment(1, "unknown-worker")
	if !errors.Is(err, ErrWorkerNotFound) {
		t.Errorf("expected ErrWorkerNotFound, got %v", err)
	}
}

func TestCompleteJobReleasesWorkerSlot(t *testing.T) {
	registry := NewWorkerRegistry()
	worker := &Worker{ID: "worker-01", Capacity: 2}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}
	if err := worker.TryAcquireSlot(); err != nil {
		t.Fatal(err)
	}
	if err := registry.RecordJobAssignment(1, "worker-01"); err != nil {
		t.Fatal(err)
	}

	if err := registry.CompleteJob(1); err != nil {
		t.Fatalf("CompleteJob() error: %v", err)
	}

	if got := worker.AvailableSlots(); got != 2 {
		t.Errorf("expected 2 available slots, got %d", got)
	}
}

func TestCompleteJobTwice(t *testing.T) {
	registry := NewWorkerRegistry()
	worker := &Worker{ID: "worker-01", Capacity: 2}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}
	if err := worker.TryAcquireSlot(); err != nil {
		t.Fatal(err)
	}
	if err := registry.RecordJobAssignment(1, "worker-01"); err != nil {
		t.Fatal(err)
	}
	if err := registry.CompleteJob(1); err != nil {
		t.Fatal(err)
	}

	err := registry.CompleteJob(1)
	if !errors.Is(err, ErrJobNotTracked) {
		t.Errorf("expected ErrJobNotTracked, got %v", err)
	}
}

func TestRecordInvalidJobID(t *testing.T) {
	registry := NewWorkerRegistry()

	err := registry.RecordJobAssignment(0, "worker-01")
	if !errors.Is(err, ErrInvalidJobID) {
		t.Errorf("expected ErrInvalidJobID, got %v", err)
	}
}

func TestCompleteInvalidJobID(t *testing.T) {
	registry := NewWorkerRegistry()

	err := registry.CompleteJob(0)
	if !errors.Is(err, ErrInvalidJobID) {
		t.Errorf("expected ErrInvalidJobID, got %v", err)
	}
}
