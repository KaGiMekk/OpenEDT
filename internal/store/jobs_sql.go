package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/pluginsandbox"
)

func (s *SQLStore) CreateParserJob(ctx context.Context, input graph.CreateParserJobInput) (*graph.Job, error) {
	input = normalizeParserJobInput(input)
	if err := graph.ValidateParserJobInput(input); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	if err := ensureProjectTx(ctx, tx, input.ProjectID); err != nil {
		return nil, err
	}
	if input.ArtifactID != "" {
		if err := ensureArtifactInProject(ctx, tx, input.ProjectID, input.ArtifactID); err != nil {
			return nil, NotFoundError{Resource: "artifact", ID: input.ArtifactID}
		}
	}
	payload, err := json.Marshal(parserJobPayload(input))
	if err != nil {
		return nil, err
	}
	jobID := uuid.NewString()
	job, err := scanJob(tx.QueryRowContext(ctx, `
		INSERT INTO jobs (id, project_id, job_type, payload)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, COALESCE(project_id::text, ''), job_type, status, priority, payload,
		          attempts, max_attempts, run_after, COALESCE(locked_by, ''), locked_at,
		          COALESCE(error, ''), created_at, finished_at
	`, jobID, input.ProjectID, pluginsandbox.JobTypeParserRun, payload))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return job, nil
}

func (s *SQLStore) ListProjectJobs(ctx context.Context, projectID string, jobType string, limit int) ([]*graph.Job, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []any{projectID, limit}
	filter := "WHERE project_id = $1"
	if jobType != "" {
		filter += " AND job_type = $3"
		args = append(args, jobType)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, COALESCE(project_id::text, ''), job_type, status, priority, payload,
		       attempts, max_attempts, run_after, COALESCE(locked_by, ''), locked_at,
		       COALESCE(error, ''), created_at, finished_at
		FROM jobs
		`+filter+`
		ORDER BY created_at DESC, id ASC
		LIMIT $2
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []*graph.Job{}
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func scanJob(row scanner) (*graph.Job, error) {
	job := &graph.Job{}
	var payload []byte
	var lockedAt sql.NullTime
	var finishedAt sql.NullTime
	err := row.Scan(
		&job.ID,
		&job.ProjectID,
		&job.JobType,
		&job.Status,
		&job.Priority,
		&payload,
		&job.Attempts,
		&job.MaxAttempts,
		&job.RunAfter,
		&job.LockedBy,
		&lockedAt,
		&job.Error,
		&job.CreatedAt,
		&finishedAt,
	)
	if err != nil {
		return nil, err
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &job.Payload); err != nil {
			return nil, err
		}
	}
	if lockedAt.Valid {
		job.LockedAt = &lockedAt.Time
	}
	if finishedAt.Valid {
		job.FinishedAt = &finishedAt.Time
	}
	return job, nil
}
