package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Job struct {
	ID          string
	ProjectID   string
	JobType     string
	Status      string
	Payload     []byte
	Attempts    int
	MaxAttempts int
	CreatedAt   time.Time
}

func Open(databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(2)
	return db, nil
}

func Claim(ctx context.Context, db *sql.DB, workerID string) (*Job, error) {
	return ClaimTypes(ctx, db, workerID, nil)
}

func ClaimTypes(ctx context.Context, db *sql.DB, workerID string, jobTypes []string) (*Job, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	job := &Job{}
	var projectID sql.NullString
	query, args := claimQuery(jobTypes)
	err = tx.QueryRowContext(ctx, query, args...).Scan(&job.ID, &projectID, &job.JobType, &job.Status, &job.Payload, &job.Attempts, &job.MaxAttempts, &job.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job.ProjectID = projectID.String

	_, err = tx.ExecContext(ctx, `
		UPDATE jobs
		SET status = 'running',
		    locked_by = $1,
		    locked_at = now(),
		    attempts = attempts + 1
		WHERE id = $2
	`, workerID, job.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return job, nil
}

func claimQuery(jobTypes []string) (string, []any) {
	query := `
		SELECT id::text, project_id::text, job_type, status, payload, attempts, max_attempts, created_at
		FROM jobs
		WHERE status = 'queued'
		  AND run_after <= now()
		  AND attempts < max_attempts`
	normalized := normalizeJobTypes(jobTypes)
	args := make([]any, 0, len(normalized))
	if len(normalized) > 0 {
		placeholders := make([]string, 0, len(normalized))
		for i, jobType := range normalized {
			placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
			args = append(args, jobType)
		}
		query += "\n\t\t  AND job_type IN (" + strings.Join(placeholders, ", ") + ")"
	}
	query += `
		ORDER BY priority ASC, created_at ASC
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	`
	return query, args
}

func normalizeJobTypes(jobTypes []string) []string {
	normalized := make([]string, 0, len(jobTypes))
	seen := make(map[string]struct{}, len(jobTypes))
	for _, jobType := range jobTypes {
		jobType = strings.TrimSpace(jobType)
		if jobType == "" {
			continue
		}
		if _, ok := seen[jobType]; ok {
			continue
		}
		seen[jobType] = struct{}{}
		normalized = append(normalized, jobType)
	}
	return normalized
}

func Enqueue(ctx context.Context, db *sql.DB, projectID string, jobType string, payload []byte) (string, error) {
	jobID := uuid.NewString()
	_, err := db.ExecContext(ctx, `
		INSERT INTO jobs (id, project_id, job_type, payload)
		VALUES ($1, $2, $3, $4)
	`, jobID, nullIfEmpty(projectID), jobType, payload)
	return jobID, err
}

func Complete(ctx context.Context, db *sql.DB, jobID string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE jobs
		SET status = 'completed',
		    finished_at = now(),
		    locked_by = NULL,
		    locked_at = NULL
		WHERE id = $1
	`, jobID)
	return err
}

func CompleteWithPayload(ctx context.Context, db *sql.DB, jobID string, payload []byte) error {
	_, err := db.ExecContext(ctx, `
		UPDATE jobs
		SET status = 'completed',
		    payload = $2,
		    finished_at = now(),
		    locked_by = NULL,
		    locked_at = NULL
		WHERE id = $1
	`, jobID, payload)
	return err
}

func Fail(ctx context.Context, db *sql.DB, jobID string, message string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE jobs
		SET status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'queued' END,
		    error = $2,
		    run_after = now() + interval '30 seconds',
		    locked_by = NULL,
		    locked_at = NULL,
		    finished_at = CASE WHEN attempts >= max_attempts THEN now() ELSE NULL END
		WHERE id = $1
	`, jobID, message)
	return err
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
