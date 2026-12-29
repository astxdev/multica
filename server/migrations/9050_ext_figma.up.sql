-- Figma as the source of a post's art (FORK). No foreign keys, per house rule.
-- The token is AES-256-GCM sealed and never returned by the API.
CREATE TABLE IF NOT EXISTS ext_figma_account (
    workspace_id UUID PRIMARY KEY,
    token_enc BYTEA NOT NULL,
    saved_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Comments the server created with art exported from Figma. Their images count
-- as a delivery of the post, like the ones in an agent's comment.
CREATE TABLE IF NOT EXISTS ext_figma_export (
    comment_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
