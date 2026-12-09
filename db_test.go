package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/url"
	"os"
	"testing"
	"time"
)

func setupTestDB(t *testing.T) *pgxpool.Pool {
	connStr := os.Getenv("DATABASE_URL")

	dbURL, err := url.Parse(connStr)
	if err != nil {
		t.Fatalf("invalid database URL: %v", err)
	}

	dbURL.Path = "/faultline_test"

	dbpool, err := pgxpool.New(context.Background(), dbURL.String())
	if err != nil {
		t.Fatalf("could not connect to test database: %v", err)
	}

	err = dbpool.Ping(context.Background())
	if err != nil {
		dbpool.Close()
		t.Fatalf("could not ping test database: %v", err)
	}

	t.Cleanup(func() {
		dbpool.Close()
	})

	return dbpool
}
func TestUpdateJobStatusSuccess(t *testing.T) {
	dbpool := setupTestDB(t)

	job := Job{
		Name:     "Status transition test",
		Priority: 3,
		Status:   JobStatusQueued,
	}

	err := insertJob(dbpool, &job)
	if err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	// First transition: QUEUED -> ASSIGNED
	err = updateJobStatus(dbpool, job.ID, JobStatusAssigned)
	if err != nil {
		t.Fatalf("failed to assign job: %v", err)
	}

	// Second transition: ASSIGNED -> RUNNING
	err = updateJobStatus(dbpool, job.ID, JobStatusRunning)
	if err != nil {
		t.Fatalf("failed to start job: %v", err)
	}

	updatedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve job: %v", err)
	}

	if updatedJob.Status != JobStatusRunning {
		t.Errorf(
			"expected status %s, got %s",
			JobStatusRunning,
			updatedJob.Status,
		)
	}
}
func TestUpdateJobStatusInvalidTransition(t *testing.T) {
	dbpool := setupTestDB(t)

	job := Job{
		Name:     "Invalid transition test",
		Priority: 2,
		Status:   JobStatusQueued,
	}

	err := insertJob(dbpool, &job)
	if err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	err = updateJobStatus(dbpool, job.ID, JobStatusCompleted)

	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf(
			"expected ErrInvalidTransition, got %v",
			err,
		)
	}

	unchangedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve job: %v", err)
	}

	if unchangedJob.Status != JobStatusQueued {
		t.Errorf(
			"expected status PENDING, got %s",
			unchangedJob.Status,
		)
	}
}
func TestUpdateJobStatusNotFound(t *testing.T) {
	dbpool := setupTestDB(t)

	err := updateJobStatus(dbpool, -1, JobStatusRunning)

	if !errors.Is(err, ErrJobNotFound) {
		t.Errorf(
			"expected ErrJobNotFound, got %v",
			err,
		)
	}
}
func TestGetNextJob(t *testing.T) {
	dbpool := setupTestDB(t)
	_, err := dbpool.Exec(context.Background(), "DELETE FROM jobs")
	if err != nil {
		t.Fatalf("failed to clean test database: %v", err)
	}
	jobs := []Job{
		{
			Name:     "Email Report",
			Priority: 2,
			Status:   JobStatusQueued,
		},
		{
			Name:     "Generate Invoice",
			Priority: 5,
			Status:   JobStatusQueued,
		},
		{
			Name:     "Backup Data",
			Priority: 3,
			Status:   JobStatusQueued,
		},
		{
			Name:     "Send Notification",
			Priority: 5,
			Status:   JobStatusQueued,
		},
	}

	// Clean up only jobs created by this test.
	t.Cleanup(func() {
		for _, job := range jobs {
			if job.ID == 0 {
				continue
			}

			_, err := dbpool.Exec(
				context.Background(),
				"DELETE FROM jobs WHERE id = $1",
				job.ID,
			)

			if err != nil {
				t.Errorf("cleanup failed for job %d: %v", job.ID, err)
			}
		}
	})

	// Insert test jobs.
	for i := range jobs {
		err := insertJob(dbpool, &jobs[i])
		if err != nil {
			t.Fatalf("failed to insert test job: %v", err)
		}
	}

	// Test highest priority and oldest job selection.
	nextJob, err := getNextJob(dbpool)
	if err != nil {
		t.Fatalf("failed to get next job: %v", err)
	}

	t.Logf(
		"Selected Job: ID=%d, Name=%s, Priority=%d, Status=%s",
		nextJob.ID,
		nextJob.Name,
		nextJob.Priority,
		nextJob.Status,
	)

	if nextJob.ID != jobs[1].ID {
		t.Errorf(
			"expected job ID %d, got %d",
			jobs[1].ID,
			nextJob.ID,
		)
	}

	if nextJob.Name != "Generate Invoice" {
		t.Errorf(
			"expected Generate Invoice, got %s",
			nextJob.Name,
		)
	}

	// Remove only the queued jobs created by this test.
	for _, job := range jobs {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Fatalf("failed to delete test job: %v", err)
		}
	}

	// Test when no queued jobs exist.
	nonQueuedJob := Job{
		Name:     "Completed Job",
		Priority: 5,
		Status:   JobStatusCompleted,
	}

	err = insertJob(dbpool, &nonQueuedJob)
	if err != nil {
		t.Fatalf("failed to insert completed job: %v", err)
	}
	// Test empty queue.
	_, err = getNextJob(dbpool)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("expected pgx.ErrNoRows, got %v", err)
	}

	// Clean up completed job.
	_, err = dbpool.Exec(
		context.Background(),
		"DELETE FROM jobs WHERE id = $1",
		nonQueuedJob.ID,
	)
	if err != nil {
		t.Errorf("cleanup failed: %v", err)
	}
}
func TestClaimNextJob(t *testing.T) {
	dbpool := setupTestDB(t)

	jobs := []*Job{
		{Name: "Low Priority", Priority: 2, Status: JobStatusQueued},
		{Name: "High Priority", Priority: 5, Status: JobStatusQueued},
		{Name: "Medium Priority", Priority: 3, Status: JobStatusQueued},
	}

	for _, job := range jobs {
		if err := insertJob(dbpool, job); err != nil {
			t.Fatalf("failed to insert job: %v", err)
		}
	}

	t.Cleanup(func() {
		for _, job := range jobs {
			if job.ID != 0 {
				_, err := dbpool.Exec(
					context.Background(),
					"DELETE FROM jobs WHERE id = $1",
					job.ID,
				)
				if err != nil {
					t.Errorf("failed to clean up job %d: %v", job.ID, err)
				}
			}
		}
	})

	claimedJob, err := claimNextJob(context.Background(), dbpool)
	if err != nil {
		t.Fatalf("claimNextJob returned an error: %v", err)
	}

	if claimedJob.ID != jobs[1].ID {
		t.Errorf("expected job ID %d, got %d",
			jobs[1].ID, claimedJob.ID)
	}

	if claimedJob.Status != JobStatusAssigned {
		t.Errorf("expected status ASSIGNED, got %s",
			claimedJob.Status)
	}
}
func TestConcurrentClaimNextJob(t *testing.T) {
	dbpool := setupTestDB(t)

	jobs := []*Job{
		{Name: "Concurrent Job A", Priority: 5, Status: JobStatusQueued},
		{Name: "Concurrent Job B", Priority: 3, Status: JobStatusQueued},
	}

	// Clean up only jobs created by this test.
	t.Cleanup(func() {
		for _, job := range jobs {
			if job.ID == 0 {
				continue
			}

			_, err := dbpool.Exec(
				context.Background(),
				"DELETE FROM jobs WHERE id = $1",
				job.ID,
			)
			if err != nil {
				t.Errorf("cleanup failed for job %d: %v", job.ID, err)
			}
		}
	})

	// Insert both jobs.
	for _, job := range jobs {
		if err := insertJob(dbpool, job); err != nil {
			t.Fatalf("failed to insert job: %v", err)
		}
	}

	type claimResult struct {
		job *Job
		err error
	}

	results := make(chan claimResult, 2)
	start := make(chan struct{})

	// Simulate two schedulers.
	for i := 0; i < 2; i++ {
		go func() {
			<-start

			job, err := claimNextJob(context.Background(), dbpool)
			results <- claimResult{
				job: job,
				err: err,
			}
		}()
	}

	// Release both goroutines at approximately the same time.
	close(start)

	first := <-results
	second := <-results

	if first.err != nil {
		t.Fatalf("first scheduler failed: %v", first.err)
	}

	if second.err != nil {
		t.Fatalf("second scheduler failed: %v", second.err)
	}

	if first.job.ID == second.job.ID {
		t.Fatalf(
			"both schedulers claimed the same job: ID %d",
			first.job.ID,
		)
	}

	if first.job.Status != JobStatusAssigned ||
		second.job.Status != JobStatusAssigned {
		t.Errorf("expected both jobs to be ASSIGNED")
	}
}
func TestClaimNextJobSkipsLockedJob(t *testing.T) {
	dbpool := setupTestDB(t)
	ctx := context.Background()

	jobs := []*Job{
		{Name: "Locked High Priority", Priority: 5, Status: JobStatusQueued},
		{Name: "Available Lower Priority", Priority: 3, Status: JobStatusQueued},
	}

	// Insert test jobs.
	for _, job := range jobs {
		if err := insertJob(dbpool, job); err != nil {
			t.Fatalf("failed to insert job: %v", err)
		}
	}

	// Clean up only this test's jobs.
	t.Cleanup(func() {
		for _, job := range jobs {
			if job.ID == 0 {
				continue
			}

			_, err := dbpool.Exec(
				ctx,
				"DELETE FROM jobs WHERE id = $1",
				job.ID,
			)
			if err != nil {
				t.Errorf("cleanup failed for job %d: %v", job.ID, err)
			}
		}
	})

	// Transaction A locks the highest-priority job.
	tx, err := dbpool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	var lockedJobID int

	err = tx.QueryRow(ctx, `
        SELECT id
        FROM jobs
        WHERE status = $1
        ORDER BY priority DESC, id ASC
        LIMIT 1
        FOR UPDATE
    `, JobStatusQueued).Scan(&lockedJobID)

	if err != nil {
		t.Fatalf("failed to lock job: %v", err)
	}

	if lockedJobID != jobs[0].ID {
		t.Fatalf("expected to lock job %d, got %d",
			jobs[0].ID, lockedJobID)
	}

	// Scheduler B should skip the locked job.
	claimedJob, err := claimNextJob(context.Background(), dbpool)
	if err != nil {
		t.Fatalf("failed to claim next available job: %v", err)
	}

	if claimedJob.ID != jobs[1].ID {
		t.Errorf("expected job %d, got job %d",
			jobs[1].ID, claimedJob.ID)
	}

	if claimedJob.Status != JobStatusAssigned {
		t.Errorf("expected ASSIGNED, got %s", claimedJob.Status)
	}

	// Release Transaction A's lock.
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("failed to commit transaction: %v", err)
	}

	// Verify Job A was not assigned.
	lockedJob, err := getJobByID(dbpool, jobs[0].ID)
	if err != nil {
		t.Fatalf("failed to retrieve locked job: %v", err)
	}

	if lockedJob.Status != JobStatusQueued {
		t.Errorf("expected locked job to remain QUEUED, got %s",
			lockedJob.Status)
	}
}
func TestRunScheduler(t *testing.T) {
	dbpool := setupTestDB(t)

	job := &Job{
		Name:     "Scheduler Test",
		Priority: 3,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("failed to clean up job: %v", err)
		}
	})

	registry := NewWorkerRegistry()

	worker := &Worker{
		ID:       "scheduler-test-worker",
		Capacity: 1,
	}

	if err := registry.Register(worker); err != nil {
		t.Fatalf("failed to register worker: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})

	go func() {
		defer close(done)
		runSchedulerWithWorkers(ctx, dbpool, registry, time.Hour)
	}()

	deadline := time.After(2 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-deadline:
			t.Fatal("scheduler did not claim the job")

		case <-ticker.C:
			updatedJob, err := getJobByID(dbpool, job.ID)
			if err != nil {
				t.Fatalf("failed to retrieve job: %v", err)
			}

			if updatedJob.Status == JobStatusAssigned {
				cancel()

				select {
				case <-done:
					return
				case <-time.After(time.Second):
					t.Fatal("scheduler did not stop after cancellation")
				}
			}
		}
	}
}
func TestProcessNextJobCancelledContext(t *testing.T) {
	dbpool := setupTestDB(t)

	// Insert a queued job.
	job := &Job{
		Name:     "Cancelled Scheduler Test",
		Priority: 3,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	// Clean up the inserted job after the test.
	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("failed to clean up job: %v", err)
		}
	})

	// Create an already-cancelled context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Attempt to process the next job.
	processNextJob(ctx, dbpool)

	// Verify that the job was not claimed.
	updatedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve job: %v", err)
	}

	if updatedJob.Status != JobStatusQueued {
		t.Errorf(
			"expected job status %s, got %s",
			JobStatusQueued,
			updatedJob.Status,
		)
	}
}

func TestRunSchedulerRejectsInvalidInterval(t *testing.T) {
	tests := []struct {
		name     string
		interval time.Duration
	}{
		{
			name:     "zero interval",
			interval: 0,
		},
		{
			name:     "negative interval",
			interval: -time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runScheduler(context.Background(), nil, tt.interval)

			if !errors.Is(err, ErrInvalidSchedulerInterval) {
				t.Fatalf("expected ErrInvalidSchedulerInterval, got %v", err)
			}
		})
	}
}
func TestUnassignedJobHasNilWorkerID(t *testing.T) {
	dbpool := setupTestDB(t)

	job := Job{
		Name:     "Test Assignment",
		Priority: 3,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, &job); err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	retrieved, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve job: %v", err)
	}

	if retrieved.AssignedWorkerID != nil {
		t.Fatalf(
			"expected nil AssignedWorkerID, got %v",
			*retrieved.AssignedWorkerID,
		)
	}
}

func TestClaimNextJobForWorker(t *testing.T) {
	dbpool := setupTestDB(t)
	ctx := context.Background()

	// Remove leftover queued jobs so this test is deterministic.
	_, err := dbpool.Exec(
		ctx,
		"DELETE FROM jobs WHERE status = $1",
		JobStatusQueued,
	)
	if err != nil {
		t.Fatalf("failed to clean queued jobs: %v", err)
	}

	job := Job{
		Name:     "Worker Assignment Test",
		Priority: 5,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, &job); err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			ctx,
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	workerID := "worker-01"

	// Claim the job for the specified worker.
	claimedJob, err := claimNextJobForWorker(ctx, dbpool, workerID)
	if err != nil {
		t.Fatalf("failed to claim job: %v", err)
	}

	// Verify the returned job.
	if claimedJob.Status != JobStatusAssigned {
		t.Errorf(
			"expected status ASSIGNED, got %s",
			claimedJob.Status,
		)
	}

	if claimedJob.AssignedWorkerID == nil {
		t.Fatal("expected assigned worker ID, got nil")
	}

	if *claimedJob.AssignedWorkerID != workerID {
		t.Errorf(
			"expected worker ID %s, got %s",
			workerID,
			*claimedJob.AssignedWorkerID,
		)
	}

	// Verify that the assignment was persisted in PostgreSQL.
	storedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve stored job: %v", err)
	}

	if storedJob.Status != JobStatusAssigned {
		t.Errorf("expected stored status ASSIGNED, got %s", storedJob.Status)
	}

	if storedJob.AssignedWorkerID == nil ||
		*storedJob.AssignedWorkerID != workerID {
		t.Errorf("worker assignment was not persisted correctly")
	}
}

func TestProcessNextJobReleasesSlotWhenQueueIsEmpty(t *testing.T) {
	dbpool := setupTestDB(t)
	ctx := context.Background()

	// Ensure the test queue is empty.
	_, err := dbpool.Exec(
		ctx,
		"DELETE FROM jobs WHERE status = $1",
		JobStatusQueued,
	)
	if err != nil {
		t.Fatalf("failed to clear queued jobs: %v", err)
	}

	registry := NewWorkerRegistry()
	worker := &Worker{
		ID:       "empty-queue-worker",
		Capacity: 2,
	}

	if err := registry.Register(worker); err != nil {
		t.Fatalf("failed to register worker: %v", err)
	}

	processNextJobWithWorkers(ctx, dbpool, registry)

	if got := worker.AvailableSlots(); got != 2 {
		t.Errorf("expected 2 available slots, got %d", got)
	}
}

func TestSchedulerAssignsJobToAvailableWorker(t *testing.T) {
	dbpool := setupTestDB(t)
	ctx := context.Background()

	// Keep this test deterministic.
	_, err := dbpool.Exec(
		ctx,
		"DELETE FROM jobs WHERE status = $1",
		JobStatusQueued,
	)
	if err != nil {
		t.Fatalf("failed to clear queued jobs: %v", err)
	}

	job := &Job{
		Name:     "Scheduler Worker Integration",
		Priority: 5,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatalf("failed to insert job: %v", err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	registry := NewWorkerRegistry()
	worker := &Worker{
		ID:       "integration-worker",
		Capacity: 1,
	}

	if err := registry.Register(worker); err != nil {
		t.Fatalf("failed to register worker: %v", err)
	}

	processNextJobWithWorkers(ctx, dbpool, registry)

	assignedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatalf("failed to retrieve job: %v", err)
	}

	if assignedJob.Status != JobStatusAssigned {
		t.Fatalf("expected ASSIGNED, got %s", assignedJob.Status)
	}

	if assignedJob.AssignedWorkerID == nil {
		t.Fatal("expected assigned worker ID, got nil")
	}

	if *assignedJob.AssignedWorkerID != worker.ID {
		t.Errorf(
			"expected worker %s, got %s",
			worker.ID,
			*assignedJob.AssignedWorkerID,
		)
	}

	if got := worker.AvailableSlots(); got != 0 {
		t.Errorf("expected 0 available slots, got %d", got)
	}
	if err := registry.CompleteJob(job.ID); err != nil {
		t.Fatalf("expected job assignment to be tracked: %v", err)
	}

	if got := worker.AvailableSlots(); got != worker.Capacity {
		t.Errorf("expected all worker slots to be available, got %d", got)
	}
}
func TestCompleteJobInDB(t *testing.T) {
	dbpool := setupTestDB(t)

	job := &Job{
		Name:     "Completion Test",
		Priority: 5,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(context.Background(),
			"DELETE FROM jobs WHERE id = $1", job.ID)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	if err := updateJobStatus(dbpool, job.ID, JobStatusAssigned); err != nil {
		t.Fatal(err)
	}

	if err := updateJobStatus(dbpool, job.ID, JobStatusRunning); err != nil {
		t.Fatal(err)
	}

	if err := completeJobInDB(dbpool, job.ID); err != nil {
		t.Fatalf("completion failed: %v", err)
	}

	completedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if completedJob.Status != JobStatusCompleted {
		t.Errorf("expected COMPLETED, got %s", completedJob.Status)
	}
}
func TestCompleteJobInDBRejectsAssignedJob(t *testing.T) {
	dbpool := setupTestDB(t)

	job := &Job{
		Name:     "Invalid Completion Test",
		Priority: 5,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(context.Background(),
			"DELETE FROM jobs WHERE id = $1", job.ID)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	if err := updateJobStatus(dbpool, job.ID, JobStatusAssigned); err != nil {
		t.Fatal(err)
	}

	err := completeJobInDB(dbpool, job.ID)

	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}
func TestCompleteNonexistentJob(t *testing.T) {
	dbpool := setupTestDB(t)

	err := completeJobInDB(dbpool, -999)

	if !errors.Is(err, ErrJobNotFound) {
		t.Errorf("expected ErrJobNotFound, got %v", err)
	}
}

func TestCompleteJobLifecycle(t *testing.T) {
	dbpool := setupTestDB(t)
	//ctx := context.Background()

	job := &Job{
		Name:     "Completion Lifecycle Test",
		Priority: 5,
		Status:   JobStatusQueued,
	}

	if err := insertJob(dbpool, job); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := dbpool.Exec(
			context.Background(),
			"DELETE FROM jobs WHERE id = $1",
			job.ID,
		)
		if err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	if err := updateJobStatus(dbpool, job.ID, JobStatusAssigned); err != nil {
		t.Fatal(err)
	}

	if err := updateJobStatus(dbpool, job.ID, JobStatusRunning); err != nil {
		t.Fatal(err)
	}

	registry := NewWorkerRegistry()
	worker := &Worker{ID: "completion-worker", Capacity: 1}

	if err := registry.Register(worker); err != nil {
		t.Fatal(err)
	}

	if err := worker.TryAcquireSlot(); err != nil {
		t.Fatal(err)
	}

	if err := registry.RecordJobAssignment(job.ID, worker.ID); err != nil {
		t.Fatal(err)
	}

	// Complete the job through the lifecycle coordinator.
	if err := completeJobLifecycle(dbpool, registry, job.ID); err != nil {
		t.Fatalf("completion lifecycle failed: %v", err)
	}

	completedJob, err := getJobByID(dbpool, job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if completedJob.Status != JobStatusCompleted {
		t.Errorf("expected COMPLETED, got %s", completedJob.Status)
	}

	if got := worker.AvailableSlots(); got != 1 {
		t.Errorf("expected 1 available slot, got %d", got)
	}

	// A duplicate completion must not release capacity again.
	err = completeJobLifecycle(dbpool, registry, job.ID)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}

	if got := worker.AvailableSlots(); got != 1 {
		t.Errorf("expected slot count to remain 1, got %d", got)
	}
}
func TestStartJobLifecycle(t *testing.T) {
    dbpool := setupTestDB(t)

    job := &Job{
        Name:     "Start Lifecycle Test",
        Priority: 5,
        Status:   JobStatusQueued,
    }

    if err := insertJob(dbpool, job); err != nil {
        t.Fatal(err)
    }

    t.Cleanup(func() {
        _, err := dbpool.Exec(context.Background(),
            "DELETE FROM jobs WHERE id = $1", job.ID)
        if err != nil {
            t.Errorf("cleanup failed: %v", err)
        }
    })

    if err := updateJobStatus(dbpool, job.ID, JobStatusAssigned); err != nil {
        t.Fatal(err)
    }

    if err := startJobLifecycle(dbpool, job.ID); err != nil {
        t.Fatalf("expected job to start: %v", err)
    }

    updatedJob, err := getJobByID(dbpool, job.ID)
    if err != nil {
        t.Fatal(err)
    }

    if updatedJob.Status != JobStatusRunning {
        t.Errorf("expected RUNNING, got %s", updatedJob.Status)
    }
}

func TestStartJobLifecycleRejectsQueuedJob(t *testing.T) {
    dbpool := setupTestDB(t)

    job := &Job{
        Name:     "Invalid Start Test",
        Priority: 5,
        Status:   JobStatusQueued,
    }

    if err := insertJob(dbpool, job); err != nil {
        t.Fatal(err)
    }

    t.Cleanup(func() {
        _, err := dbpool.Exec(context.Background(),
            "DELETE FROM jobs WHERE id = $1", job.ID)
        if err != nil {
            t.Errorf("cleanup failed: %v", err)
        }
    })

    err := startJobLifecycle(dbpool, job.ID)

    if !errors.Is(err, ErrInvalidTransition) {
        t.Fatalf("expected ErrInvalidTransition, got %v", err)
    }
}

func TestStartJobLifecycleRejectsMissingJob(t *testing.T) {
    dbpool := setupTestDB(t)

    err := startJobLifecycle(dbpool, -999)

    if !errors.Is(err, ErrJobNotFound) {
        t.Fatalf("expected ErrJobNotFound, got %v", err)
    }
}
func TestFailJobLifecycle(t *testing.T) {
    dbpool := setupTestDB(t)

    job := &Job{
        Name:     "Failure Lifecycle Test",
        Priority: 5,
        Status:   JobStatusQueued,
    }

    if err := insertJob(dbpool, job); err != nil {
        t.Fatal(err)
    }

    t.Cleanup(func() {
        _, err := dbpool.Exec(context.Background(),
            "DELETE FROM jobs WHERE id = $1", job.ID)
        if err != nil {
            t.Errorf("cleanup failed: %v", err)
        }
    })

    if err := updateJobStatus(dbpool, job.ID, JobStatusAssigned); err != nil {
        t.Fatal(err)
    }
    if err := updateJobStatus(dbpool, job.ID, JobStatusRunning); err != nil {
        t.Fatal(err)
    }

    registry := NewWorkerRegistry()
    worker := &Worker{ID: "failure-worker", Capacity: 1}

    if err := registry.Register(worker); err != nil {
        t.Fatal(err)
    }
    if err := worker.TryAcquireSlot(); err != nil {
        t.Fatal(err)
    }
    if err := registry.RecordJobAssignment(job.ID, worker.ID); err != nil {
        t.Fatal(err)
    }

    if err := failJobLifecycle(dbpool, registry, job.ID); err != nil {
        t.Fatalf("expected job failure lifecycle to succeed: %v", err)
    }

    failedJob, err := getJobByID(dbpool, job.ID)
    if err != nil {
        t.Fatal(err)
    }

    if failedJob.Status != JobStatusFailed {
        t.Errorf("expected FAILED, got %s", failedJob.Status)
    }

    if got := worker.AvailableSlots(); got != worker.Capacity {
        t.Errorf("expected worker capacity to be restored, got %d", got)
    }
}

func TestFailJobLifecycleRejectsQueuedJob(t *testing.T) {
    dbpool := setupTestDB(t)

    job := &Job{
        Name:     "Invalid Failure Test",
        Priority: 5,
        Status:   JobStatusQueued,
    }

    if err := insertJob(dbpool, job); err != nil {
        t.Fatal(err)
    }

    t.Cleanup(func() {
        _, err := dbpool.Exec(context.Background(),
            "DELETE FROM jobs WHERE id = $1", job.ID)
        if err != nil {
            t.Errorf("cleanup failed: %v", err)
        }
    })

    registry := NewWorkerRegistry()

    err := failJobLifecycle(dbpool, registry, job.ID)

    if !errors.Is(err, ErrInvalidTransition) {
        t.Fatalf("expected ErrInvalidTransition, got %v", err)
    }
}

func TestFailJobLifecycleRejectsNilRegistry(t *testing.T) {
    dbpool := setupTestDB(t)

    err := failJobLifecycle(dbpool, nil, 1)

    if err == nil {
        t.Fatal("expected error for nil registry")
    }
}