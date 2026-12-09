package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidSchedulerInterval = errors.New("scheduler interval must be positive")

// runScheduler preserves the existing scheduler interface.
// It is retained for existing tests and callers.
func runScheduler(ctx context.Context, dbpool *pgxpool.Pool, interval time.Duration) error {
	return runSchedulerWithWorkers(ctx, dbpool, nil, interval)
}

func runSchedulerWithWorkers(
	ctx context.Context,
	dbpool *pgxpool.Pool,
	registry *WorkerRegistry,
	interval time.Duration,
) error {
	if interval <= 0 {
		return ErrInvalidSchedulerInterval
	}

	if registry == nil {
		return errors.New("worker registry cannot be nil")
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	processNextJobWithWorkers(ctx, dbpool, registry)

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			processNextJobWithWorkers(ctx, dbpool, registry)
		}
	}
}

// Existing helper retained for tests that exercise cancellation.
func processNextJob(ctx context.Context, dbpool *pgxpool.Pool) {
	for {
		if ctx.Err() != nil {
			return
		}

		job, err := claimNextJob(ctx, dbpool)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, pgx.ErrNoRows) {
				return
			}

			log.Printf("scheduler: failed to claim job: %v", err)
			return
		}

		log.Printf("scheduler: claimed job %d", job.ID)
	}
}

func processNextJobWithWorkers(
	ctx context.Context,
	dbpool *pgxpool.Pool,
	registry *WorkerRegistry,
) {
	for {
		if ctx.Err() != nil {
			return
		}

		worker, err := registry.AcquireAvailableWorker()
		if err != nil {
			if errors.Is(err, ErrNoAvailableWorker) {
				return
			}

			log.Printf("scheduler: failed to acquire worker: %v", err)
			return
		}

		job, err := claimNextJobForWorker(ctx, dbpool, worker.ID)
		if err != nil {
			// The slot was reserved, but no job was assigned.
			if releaseErr := worker.ReleaseSlot(); releaseErr != nil {
				log.Printf("scheduler: failed to release worker slot: %v", releaseErr)
			}

			if ctx.Err() != nil || errors.Is(err, pgx.ErrNoRows) {
				return
			}

			log.Printf("scheduler: failed to claim job: %v", err)
			return
		}

		// Keep the slot reserved until the job finishes.
		if err := registry.RecordJobAssignment(job.ID, worker.ID); err != nil {
    log.Printf(
        "scheduler: CRITICAL: failed to track assignment for job %d and worker %s: %v",
        job.ID,
        worker.ID,
        err,
    )
    return
}

log.Printf("scheduler: assigned job %d to worker %s", job.ID, worker.ID)
	}
}

func completeJobLifecycle(
	dbpool *pgxpool.Pool,
	registry *WorkerRegistry,
	jobID int,
) error {
	if registry == nil {
		return errors.New("worker registry cannot be nil")
	}

	// First, persist completion in PostgreSQL.
	if err := completeJobInDB(dbpool, jobID); err != nil {
		return err
	}

	// Only release capacity after database completion succeeds.
	if err := registry.CompleteJob(jobID); err != nil {
		return err
	}

	log.Printf("scheduler: completed job %d", jobID)
	return nil
}
func startJobLifecycle(dbpool *pgxpool.Pool, jobID int) error {
    // Only an ASSIGNED job can transition to RUNNING.
    if err := updateJobStatus(dbpool, jobID, JobStatusRunning); err != nil {
        return err
    }

    log.Printf("scheduler: started job %d", jobID)
    return nil
}
func failJobLifecycle(
    dbpool *pgxpool.Pool,
    registry *WorkerRegistry,
    jobID int,
) error {
    if registry == nil {
        return errors.New("worker registry cannot be nil")
    }

    // Persist failure before releasing worker capacity.
    if err := updateJobStatus(dbpool, jobID, JobStatusFailed); err != nil {
        return err
    }

    if err := registry.CompleteJob(jobID); err != nil {
        return err
    }

    log.Printf("scheduler: failed job %d", jobID)
    return nil
}