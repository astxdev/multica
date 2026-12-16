-- Fork-owned tables (astx). Numbered from 9001 so they never collide with
-- upstream migration prefixes. No foreign keys, per repository rules:
-- dependent cleanup is done in application code.
CREATE TABLE ext_model (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    display_name TEXT NOT NULL,
    provider TEXT NOT NULL,
    gateway_id TEXT NOT NULL,
    tool_calling BOOLEAN NOT NULL DEFAULT false,
    anthropic_format BOOLEAN NOT NULL DEFAULT false,
    context_window INT NOT NULL DEFAULT 0 CHECK (context_window >= 0),
    cost_input DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (cost_input >= 0),
    cost_output DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (cost_output >= 0),
    is_local BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_agent_model (
    agent_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    model_id UUID NOT NULL,
    fallback_model_id UUID,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_runtime_limit (
    runtime_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    max_parallel INT NOT NULL CHECK (max_parallel > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
