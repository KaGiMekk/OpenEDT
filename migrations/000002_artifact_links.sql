CREATE TABLE IF NOT EXISTS artifact_links (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    artifact_id UUID NOT NULL REFERENCES artifacts(id),
    node_id UUID NOT NULL REFERENCES nodes(id),
    link_type TEXT NOT NULL DEFAULT 'evidence' CHECK (link_type IN ('evidence', 'reference', 'work_instruction', 'source', 'simulation_result', 'inspection_record')),
    rationale TEXT,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_artifact_links_unique_active
    ON artifact_links(project_id, artifact_id, node_id, link_type)
    WHERE archived_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_artifact_links_artifact
    ON artifact_links(project_id, artifact_id, created_at)
    WHERE archived_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_artifact_links_node
    ON artifact_links(project_id, node_id, created_at)
    WHERE archived_at IS NULL;
