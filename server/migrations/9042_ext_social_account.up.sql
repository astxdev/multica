-- The Meta token a workspace chose to keep for importing Pages (FORK).
-- AES-256-GCM sealed, never returned by the API. No foreign keys, per house rule.
CREATE TABLE IF NOT EXISTS ext_social_account (
    workspace_id UUID PRIMARY KEY,
    token_enc BYTEA NOT NULL,
    -- NULL when Meta reports no expiry (or none at all).
    expires_at TIMESTAMPTZ,
    saved_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
