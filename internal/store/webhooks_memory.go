package store

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
)

type memoryWebhookSubscription struct {
	subscription graph.WebhookSubscription
	secret       string
}

func (s *MemoryStore) CreateWebhookSubscription(_ context.Context, input graph.CreateWebhookSubscriptionInput) (*graph.WebhookSubscription, error) {
	input.EventType = strings.TrimSpace(input.EventType)
	input.TargetURL = strings.TrimSpace(input.TargetURL)
	input.Secret = strings.TrimSpace(input.Secret)
	if err := graph.ValidateWebhookSubscriptionInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	subscription := graph.WebhookSubscription{
		ID:        uuid.NewString(),
		ProjectID: input.ProjectID,
		EventType: input.EventType,
		TargetURL: input.TargetURL,
		HasSecret: input.Secret != "",
		CreatedBy: input.CreatedBy,
		CreatedAt: time.Now().UTC(),
	}
	s.webhooks[subscription.ID] = &memoryWebhookSubscription{subscription: subscription, secret: input.Secret}
	return cloneWebhookSubscription(&subscription), nil
}

func (s *MemoryStore) ListProjectWebhookSubscriptions(_ context.Context, projectID string) ([]*graph.WebhookSubscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	subscriptions := []*graph.WebhookSubscription{}
	for _, stored := range s.webhooks {
		if stored.subscription.ProjectID == projectID && stored.subscription.ArchivedAt == nil {
			subscriptions = append(subscriptions, cloneWebhookSubscription(&stored.subscription))
		}
	}
	sortWebhookSubscriptions(subscriptions)
	return subscriptions, nil
}

func (s *MemoryStore) ArchiveWebhookSubscription(_ context.Context, projectID string, webhookID string) (*graph.WebhookSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.webhooks[webhookID]
	if !ok || stored.subscription.ProjectID != projectID {
		return nil, NotFoundError{Resource: "webhook", ID: webhookID}
	}
	if stored.subscription.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "webhook", ID: webhookID}
	}
	now := time.Now().UTC()
	stored.subscription.ArchivedAt = &now
	return cloneWebhookSubscription(&stored.subscription), nil
}

func (s *MemoryStore) EnqueueWebhookDeliveries(_ context.Context, event graph.WebhookDeliveryEvent) ([]*graph.Job, error) {
	if err := normalizeWebhookDeliveryEvent(&event); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[event.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: event.ProjectID}
	}
	now := time.Now().UTC()
	jobs := []*graph.Job{}
	for _, stored := range s.webhooks {
		if stored.subscription.ProjectID != event.ProjectID || stored.subscription.EventType != event.EventType || stored.subscription.ArchivedAt != nil {
			continue
		}
		payload := webhookJobPayload(stored.subscription.ID, stored.subscription.TargetURL, stored.secret, event)
		job := &graph.Job{
			ID:          uuid.NewString(),
			ProjectID:   event.ProjectID,
			JobType:     graph.JobTypeWebhookDeliver,
			Status:      "queued",
			Priority:    100,
			Payload:     payload,
			Attempts:    0,
			MaxAttempts: 3,
			RunAfter:    now,
			CreatedAt:   now,
		}
		s.jobs[job.ID] = job
		jobs = append(jobs, cloneJob(job))
	}
	return jobs, nil
}
