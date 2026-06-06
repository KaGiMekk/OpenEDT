CREATE TABLE IF NOT EXISTS webhook_subscriptions (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    event_type TEXT NOT NULL CHECK (event_type IN ('import.committed', 'baseline.created', 'impact.completed')),
    target_url TEXT NOT NULL,
    secret TEXT,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_webhook_subscriptions_project
    ON webhook_subscriptions(project_id, created_at);

CREATE INDEX IF NOT EXISTS idx_webhook_subscriptions_active_event
    ON webhook_subscriptions(project_id, event_type)
    WHERE archived_at IS NULL;
