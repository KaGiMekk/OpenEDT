CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS organizations (
    id UUID PRIMARY KEY,
    slug TEXT UNIQUE NOT NULL,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    email TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL,
    auth_subject TEXT UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    disabled_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS organization_members (
    org_id UUID NOT NULL REFERENCES organizations(id),
    user_id UUID NOT NULL REFERENCES users(id),
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'engineer', 'reviewer', 'viewer', 'service_account')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, user_id)
);

CREATE TABLE IF NOT EXISTS projects (
    id UUID PRIMARY KEY,
    org_id UUID NOT NULL REFERENCES organizations(id),
    key TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT,
    unit_system TEXT NOT NULL DEFAULT 'SI' CHECK (unit_system IN ('SI', 'US', 'mixed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ,
    UNIQUE(org_id, key)
);

CREATE TABLE IF NOT EXISTS project_members (
    project_id UUID NOT NULL REFERENCES projects(id),
    user_id UUID NOT NULL REFERENCES users(id),
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'engineer', 'reviewer', 'viewer', 'service_account')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id)
);

CREATE TABLE IF NOT EXISTS api_keys (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    user_id UUID NOT NULL REFERENCES users(id),
    name TEXT NOT NULL,
    key_prefix TEXT NOT NULL,
    key_hash TEXT UNIQUE NOT NULL,
    scopes JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(scopes) = 'array'),
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS nodes (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    node_type TEXT NOT NULL,
    external_key TEXT,
    current_revision_id UUID,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ,
    UNIQUE(project_id, external_key)
);

CREATE TABLE IF NOT EXISTS node_revisions (
    id UUID PRIMARY KEY,
    node_id UUID NOT NULL REFERENCES nodes(id),
    revision_number INT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    properties JSONB NOT NULL DEFAULT '{}',
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    change_reason TEXT,
    UNIQUE(node_id, revision_number)
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_nodes_current_revision'
    ) THEN
        ALTER TABLE nodes
            ADD CONSTRAINT fk_nodes_current_revision
            FOREIGN KEY (current_revision_id) REFERENCES node_revisions(id);
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS edges (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    edge_type TEXT NOT NULL,
    src_node_id UUID NOT NULL REFERENCES nodes(id),
    dst_node_id UUID NOT NULL REFERENCES nodes(id),
    current_revision_id UUID,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ,
    CHECK (src_node_id <> dst_node_id)
);

CREATE TABLE IF NOT EXISTS edge_revisions (
    id UUID PRIMARY KEY,
    edge_id UUID NOT NULL REFERENCES edges(id),
    revision_number INT NOT NULL,
    rationale TEXT,
    confidence NUMERIC(4,3) NOT NULL DEFAULT 1.0 CHECK (confidence >= 0 AND confidence <= 1),
    properties JSONB NOT NULL DEFAULT '{}',
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(edge_id, revision_number)
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_edges_current_revision'
    ) THEN
        ALTER TABLE edges
            ADD CONSTRAINT fk_edges_current_revision
            FOREIGN KEY (current_revision_id) REFERENCES edge_revisions(id);
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS artifact_blobs (
    id UUID PRIMARY KEY,
    sha256 TEXT UNIQUE NOT NULL,
    blake3 TEXT,
    byte_size BIGINT NOT NULL CHECK (byte_size >= 0),
    mime_type TEXT,
    storage_bucket TEXT NOT NULL,
    storage_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS artifacts (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    blob_id UUID NOT NULL REFERENCES artifact_blobs(id),
    artifact_type TEXT NOT NULL,
    file_name TEXT NOT NULL,
    parser_status TEXT NOT NULL DEFAULT 'not_parsed',
    parser_name TEXT,
    parser_version TEXT,
    metadata JSONB NOT NULL DEFAULT '{}',
    uploaded_by UUID REFERENCES users(id),
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS baselines (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL,
    description TEXT,
    baseline_type TEXT NOT NULL,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked BOOLEAN NOT NULL DEFAULT true
);

CREATE TABLE IF NOT EXISTS baseline_items (
    baseline_id UUID NOT NULL REFERENCES baselines(id),
    item_type TEXT NOT NULL CHECK (item_type IN ('node', 'edge', 'artifact')),
    item_id UUID NOT NULL,
    revision_id UUID NOT NULL,
    PRIMARY KEY (baseline_id, item_type, item_id)
);

CREATE TABLE IF NOT EXISTS jobs (
    id UUID PRIMARY KEY,
    project_id UUID REFERENCES projects(id),
    job_type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'completed', 'failed', 'cancelled')),
    priority INT NOT NULL DEFAULT 100,
    payload JSONB NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 3,
    run_after TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_by TEXT,
    locked_at TIMESTAMPTZ,
    error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS import_previews (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    status TEXT NOT NULL CHECK (status IN ('preview_ready', 'committed', 'failed')),
    parser_name TEXT NOT NULL,
    parser_version TEXT NOT NULL,
    manifest JSONB NOT NULL,
    preview JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    committed_at TIMESTAMPTZ,
    error TEXT
);

CREATE TABLE IF NOT EXISTS search_documents (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id),
    resource_type TEXT NOT NULL,
    resource_id UUID NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    tags TEXT[] NOT NULL DEFAULT '{}',
    search_vector TSVECTOR,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(resource_type, resource_id)
);

CREATE TABLE IF NOT EXISTS audit_events (
    id UUID PRIMARY KEY,
    org_id UUID NOT NULL REFERENCES organizations(id),
    project_id UUID REFERENCES projects(id),
    actor_id UUID REFERENCES users(id),
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id UUID,
    request_id TEXT,
    ip_hash TEXT,
    before JSONB,
    after JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_projects_org ON projects(org_id);
CREATE INDEX IF NOT EXISTS idx_api_keys_project ON api_keys(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys(key_hash) WHERE revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_nodes_project_type ON nodes(project_id, node_type);
CREATE INDEX IF NOT EXISTS idx_nodes_project_external_key ON nodes(project_id, external_key);
CREATE INDEX IF NOT EXISTS idx_node_revisions_node_rev ON node_revisions(node_id, revision_number DESC);
CREATE INDEX IF NOT EXISTS idx_node_revisions_properties_gin ON node_revisions USING GIN(properties);

CREATE INDEX IF NOT EXISTS idx_edges_project_src ON edges(project_id, src_node_id);
CREATE INDEX IF NOT EXISTS idx_edges_project_dst ON edges(project_id, dst_node_id);
CREATE INDEX IF NOT EXISTS idx_edges_project_type_src ON edges(project_id, edge_type, src_node_id);
CREATE INDEX IF NOT EXISTS idx_edges_project_type_dst ON edges(project_id, edge_type, dst_node_id);

CREATE INDEX IF NOT EXISTS idx_artifacts_project_type ON artifacts(project_id, artifact_type);
CREATE INDEX IF NOT EXISTS idx_artifacts_metadata_gin ON artifacts USING GIN(metadata);
CREATE INDEX IF NOT EXISTS idx_jobs_status_run_after ON jobs(status, run_after, priority);
CREATE INDEX IF NOT EXISTS idx_import_previews_project_status ON import_previews(project_id, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_search_documents_vector ON search_documents USING GIN(search_vector);
CREATE INDEX IF NOT EXISTS idx_search_documents_project ON search_documents(project_id);
CREATE INDEX IF NOT EXISTS idx_audit_events_project_created ON audit_events(project_id, created_at DESC);
