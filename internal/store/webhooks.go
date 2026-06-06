package store

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/openedt/openedt/internal/graph"
)

func normalizeWebhookDeliveryEvent(event *graph.WebhookDeliveryEvent) error {
	if event == nil {
		return errors.New("webhook event is required")
	}
	event.SchemaVersion = graph.WebhookDeliverySchemaV1
	event.EventType = strings.TrimSpace(event.EventType)
	event.ProjectID = strings.TrimSpace(event.ProjectID)
	event.ResourceType = strings.TrimSpace(event.ResourceType)
	event.ResourceID = strings.TrimSpace(event.ResourceID)
	if event.ProjectID == "" {
		return errors.New("project_id is required")
	}
	switch event.EventType {
	case graph.WebhookEventImportCommitted, graph.WebhookEventBaselineCreated, graph.WebhookEventImpactCompleted:
	default:
		return errors.New("unsupported webhook event_type")
	}
	if event.ResourceType == "" {
		return errors.New("resource_type is required")
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if event.Data == nil {
		event.Data = map[string]any{}
	}
	return nil
}

func webhookJobPayload(subscriptionID string, targetURL string, secret string, event graph.WebhookDeliveryEvent) map[string]any {
	payload := map[string]any{
		"subscription_id": subscriptionID,
		"target_url":      targetURL,
		"event": map[string]any{
			"schema_version": event.SchemaVersion,
			"event_type":     event.EventType,
			"project_id":     event.ProjectID,
			"resource_type":  event.ResourceType,
			"occurred_at":    event.OccurredAt.Format(time.RFC3339Nano),
			"data":           event.Data,
		},
	}
	if event.ResourceID != "" {
		payload["event"].(map[string]any)["resource_id"] = event.ResourceID
	}
	if secret != "" {
		payload["secret"] = secret
	}
	return payload
}

func cloneWebhookSubscription(subscription *graph.WebhookSubscription) *graph.WebhookSubscription {
	if subscription == nil {
		return nil
	}
	out := *subscription
	if subscription.ArchivedAt != nil {
		archivedAt := *subscription.ArchivedAt
		out.ArchivedAt = &archivedAt
	}
	return &out
}

func sortWebhookSubscriptions(subscriptions []*graph.WebhookSubscription) {
	sort.SliceStable(subscriptions, func(i, j int) bool {
		if subscriptions[i].CreatedAt.Equal(subscriptions[j].CreatedAt) {
			return subscriptions[i].ID < subscriptions[j].ID
		}
		return subscriptions[i].CreatedAt.Before(subscriptions[j].CreatedAt)
	})
}
