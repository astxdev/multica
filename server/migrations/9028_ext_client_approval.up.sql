-- Client approval of a social post through a public link (FORK). One row per
-- link; the link is bound to the exact content the client was shown.
-- No foreign keys, per repository rules; workspace cleanup is explicit.
CREATE TABLE ext_client_approval (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    project_id UUID NOT NULL,
    -- Copy of the project contact at the time the link was created.
    contact_name TEXT NOT NULL,
    contact_phone TEXT NOT NULL,
    -- SHA-256 of the token; the token itself is shown once and never stored.
    token_hash TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'changes_requested', 'cancelled')),
    feedback TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    decided_at TIMESTAMPTZ,
    sent_at TIMESTAMPTZ,
    reminded_at TIMESTAMPTZ,
    send_error TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
