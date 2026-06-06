CREATE TABLE IF NOT EXISTS baseline_signatures (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    baseline_id UUID NOT NULL REFERENCES baselines(id) ON DELETE CASCADE,
    signer_id UUID NOT NULL REFERENCES users(id),
    decision TEXT NOT NULL CHECK (decision IN ('approved', 'rejected')),
    comment TEXT NOT NULL DEFAULT '',
    signed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_baseline_signatures_project
    ON baseline_signatures(project_id, signed_at);

CREATE INDEX IF NOT EXISTS idx_baseline_signatures_baseline
    ON baseline_signatures(baseline_id, signed_at);
