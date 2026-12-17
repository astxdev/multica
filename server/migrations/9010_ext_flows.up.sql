-- Fork-owned tables for flows: drafts, published versions, services and
-- executions (RF-24 to RF-29). No foreign keys, per repository rules.
CREATE TABLE ext_flow (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    name TEXT NOT NULL,
    draft JSONB NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_flow_version (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    flow_id UUID NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    graph JSONB NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_service (
    flow_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    version_id UUID NOT NULL,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    webhook_token_hash TEXT,
    cron TEXT,
    timezone TEXT NOT NULL DEFAULT 'America/Sao_Paulo',
    next_run_at TIMESTAMPTZ,
    updated_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_flow_run (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    flow_id UUID NOT NULL,
    version_id UUID NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'cancelled')),
    trigger TEXT NOT NULL,
    current_node TEXT NOT NULL,
    input JSONB NOT NULL,
    output JSONB,
    error TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);

CREATE TABLE ext_flow_node_run (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    run_id UUID NOT NULL,
    node_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed')),
    input JSONB,
    output JSONB,
    issue_id UUID,
    error TEXT NOT NULL DEFAULT '',
    decided_by UUID,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);
