package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/pluginsandbox"
)

func (s *MemoryStore) CreateParserJob(_ context.Context, input graph.CreateParserJobInput) (*graph.Job, error) {
	input = normalizeParserJobInput(input)
	if err := graph.ValidateParserJobInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if input.ArtifactID != "" {
		artifact := s.artifacts[input.ArtifactID]
		if artifact == nil || artifact.ProjectID != input.ProjectID || artifact.ArchivedAt != nil {
			return nil, NotFoundError{Resource: "artifact", ID: input.ArtifactID}
		}
	}
	now := time.Now().UTC()
	job := &graph.Job{
		ID:          uuid.NewString(),
		ProjectID:   input.ProjectID,
		JobType:     pluginsandbox.JobTypeParserRun,
		Status:      "queued",
		Priority:    100,
		Payload:     parserJobPayload(input),
		Attempts:    0,
		MaxAttempts: 3,
		RunAfter:    now,
		CreatedAt:   now,
	}
	s.jobs[job.ID] = job
	return cloneJob(job), nil
}

func (s *MemoryStore) ListProjectJobs(_ context.Context, projectID string, jobType string, limit int) ([]*graph.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	jobType = strings.TrimSpace(jobType)
	jobs := []*graph.Job{}
	for _, job := range s.jobs {
		if job.ProjectID != projectID {
			continue
		}
		if jobType != "" && job.JobType != jobType {
			continue
		}
		jobs = append(jobs, cloneJob(job))
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].ID < jobs[j].ID
		}
		return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
	})
	if len(jobs) > limit {
		jobs = jobs[:limit]
	}
	return jobs, nil
}

func normalizeParserJobInput(input graph.CreateParserJobInput) graph.CreateParserJobInput {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.PluginScriptPath = strings.TrimSpace(input.PluginScriptPath)
	input.InputPath = strings.TrimSpace(input.InputPath)
	input.ArtifactID = strings.TrimSpace(input.ArtifactID)
	input.Interpreter = strings.TrimSpace(input.Interpreter)
	return input
}

func parserJobPayload(input graph.CreateParserJobInput) map[string]any {
	payload := map[string]any{
		"plugin_script_path": input.PluginScriptPath,
	}
	if input.InputPath != "" {
		payload["input_path"] = input.InputPath
	}
	if input.ArtifactID != "" {
		payload["artifact_id"] = input.ArtifactID
	}
	if input.Interpreter != "" {
		payload["interpreter"] = input.Interpreter
	}
	return payload
}

func cloneJob(job *graph.Job) *graph.Job {
	if job == nil {
		return nil
	}
	out := *job
	out.Payload = cloneMap(job.Payload)
	if job.LockedAt != nil {
		lockedAt := *job.LockedAt
		out.LockedAt = &lockedAt
	}
	if job.FinishedAt != nil {
		finishedAt := *job.FinishedAt
		out.FinishedAt = &finishedAt
	}
	return &out
}
