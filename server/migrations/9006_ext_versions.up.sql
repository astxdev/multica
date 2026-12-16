-- Fork-owned tables for skill versions, agent versions and the agent version
-- each task ran with (RF-16, RF-17, RF-22). No foreign keys, per repository rules.
CREATE TABLE ext_skill_version (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    skill_id UUID NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    description TEXT NOT NULL,
    content TEXT NOT NULL,
    files JSONB NOT NULL,
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_agent_skill_pin (
    agent_id UUID NOT NULL,
    skill_id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    version_id UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, skill_id)
);

CREATE TABLE ext_agent_version (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    fingerprint TEXT NOT NULL,
    snapshot JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_task_agent_version (
    task_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    version INT NOT NULL
);
