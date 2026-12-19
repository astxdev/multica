-- Social publishing: Meta connections (a Facebook Page and, optionally, the
-- Instagram account linked to it) and the queue of posts to publish.
-- No foreign keys, per repository rules; workspace cleanup is explicit
-- (ext.DeleteWorkspaceData).
CREATE TABLE ext_social_connection (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    name TEXT NOT NULL,
    page_id TEXT NOT NULL,
    page_name TEXT NOT NULL DEFAULT '',
    ig_user_id TEXT NOT NULL DEFAULT '',
    -- AES-256-GCM sealed access token (see ext.SecretBox). Never returned by the API.
    token_enc BYTEA NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_social_post (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    connection_id UUID NOT NULL,
    run_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    platform TEXT NOT NULL CHECK (platform IN ('facebook', 'instagram')),
    caption TEXT NOT NULL,
    -- Ordered list of media: {"attachment_id": "..."} or {"url": "https://..."}.
    media JSONB NOT NULL DEFAULT '[]',
    scheduled_for TIMESTAMPTZ NOT NULL,
    -- queued: waiting for the worker; scheduled: handed to Meta for a future time;
    -- published: live; failed: see error.
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'scheduled', 'published', 'failed')),
    external_id TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    attempts INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
