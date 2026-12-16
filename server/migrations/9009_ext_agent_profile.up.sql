-- Fork-owned part of the agent card (RF-21): responsible human and the
-- input/output contracts. No foreign keys, per repository rules.
CREATE TABLE ext_agent_profile (
    agent_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    owner_user_id UUID,
    input_schema JSONB,
    output_schema JSONB,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
