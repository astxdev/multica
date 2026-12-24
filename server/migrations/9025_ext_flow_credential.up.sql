-- Credentials the HTTP node of a flow sends: one sealed header for one host.
CREATE TABLE ext_flow_credential (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    name TEXT NOT NULL,
    host TEXT NOT NULL,
    header TEXT NOT NULL,
    value_enc BYTEA NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
