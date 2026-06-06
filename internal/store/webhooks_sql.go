package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
)

func (s *SQLStore) CreateWebhookSubscription(ctx context.Context, input graph.CreateWebhookSubscriptionInput) (*graph.WebhookSubscription, error) {
	input.EventType = strings.TrimSpace(input.EventType)
	input.TargetURL = strings.TrimSpace(input.TargetURL)
	input.Secret = strings.TrimSpace(input.Secret)
	if err := graph.ValidateWebhookSubscriptionInput(input); err != nil {
		return nil, err
	}
	subscription := &graph.WebhookSubscription{
		ID:        uuid.NewString(),
		ProjectID: input.ProjectID,
		EventType: input.EventType,
		TargetURL: input.TargetURL,
		HasSecret: input.Secret != "",
		CreatedBy: input.CreatedBy,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO webhook_subscriptions (id, project_id, event_type, target_url, secret, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, subscription.ID, subscription.ProjectID, subscription.EventType, subscription.TargetURL, nullIfEmpty(input.Secret), nullIfEmpty(input.CreatedBy)).Scan(&subscription.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if err != nil {
		return nil, err
	}
	return subscription, nil
}

func (s *SQLStore) ListProjectWebhookSubscriptions(ctx context.Context, projectID string) ([]*graph.WebhookSubscription, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, project_id::text, event_type, target_url, secret IS NOT NULL,
		       COALESCE(created_by::text, ''), created_at, archived_at
		FROM webhook_subscriptions
		WHERE project_id = $1 AND archived_at IS NULL
		ORDER BY created_at ASC, id ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subscriptions := []*graph.WebhookSubscription{}
	for rows.Next() {
		subscription, err := scanWebhookSubscription(rows)
		if err != nil {
			return nil, err
		}
		subscriptions = append(subscriptions, subscription)
	}
	return subscriptions, rows.Err()
}

func (s *SQLStore) ArchiveWebhookSubscription(ctx context.Context, projectID string, webhookID string) (*graph.WebhookSubscription, error) {
	subscription, err := scanWebhookSubscription(s.db.QueryRowContext(ctx, `
		UPDATE webhook_subscriptions
		SET archived_at = now()
		WHERE project_id = $1 AND id = $2 AND archived_at IS NULL
		RETURNING id::text, project_id::text, event_type, target_url, secret IS NOT NULL,
		          COALESCE(created_by::text, ''), created_at, archived_at
	`, projectID, webhookID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "webhook", ID: webhookID}
	}
	return subscription, err
}

func (s *SQLStore) EnqueueWebhookDeliveries(ctx context.Context, event graph.WebhookDeliveryEvent) ([]*graph.Job, error) {
	if err := normalizeWebhookDeliveryEvent(&event); err != nil {
		return nil, err
	}
	if _, err := s.GetProject(ctx, event.ProjectID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, target_url, COALESCE(secret, '')
		FROM webhook_subscriptions
		WHERE project_id = $1 AND event_type = $2 AND archived_at IS NULL
		ORDER BY created_at ASC, id ASC
	`, event.ProjectID, event.EventType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type subscriptionTarget struct {
		id        string
		targetURL string
		secret    string
	}
	targets := []subscriptionTarget{}
	for rows.Next() {
		var target subscriptionTarget
		if err := rows.Scan(&target.id, &target.targetURL, &target.secret); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)
	queued := []*graph.Job{}
	for _, target := range targets {
		payload, err := json.Marshal(webhookJobPayload(target.id, target.targetURL, target.secret, event))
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
		`, jobID, event.ProjectID, graph.JobTypeWebhookDeliver, payload))
		if err != nil {
			return nil, err
		}
		queued = append(queued, job)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return queued, nil
}

func scanWebhookSubscription(row scanner) (*graph.WebhookSubscription, error) {
	subscription := &graph.WebhookSubscription{}
	var archivedAt sql.NullTime
	err := row.Scan(
		&subscription.ID,
		&subscription.ProjectID,
		&subscription.EventType,
		&subscription.TargetURL,
		&subscription.HasSecret,
		&subscription.CreatedBy,
		&subscription.CreatedAt,
		&archivedAt,
	)
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		subscription.ArchivedAt = &archivedAt.Time
	}
	return subscription, nil
}
