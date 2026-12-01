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