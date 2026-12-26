-- The agency's client record (FORK): one per client, tied to its project.
-- No foreign keys, per house rule; indexes are built in their own files.
CREATE TABLE IF NOT EXISTS ext_client (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    project_id UUID,
    name TEXT NOT NULL,
    document TEXT NOT NULL DEFAULT '',
    services TEXT[] NOT NULL DEFAULT '{}',
    brand JSONB NOT NULL DEFAULT '{}',
    catalog_style TEXT NOT NULL DEFAULT '',
    -- SHA-256 of the key agents use to read this client; NULL means none issued.
    key_hash BYTEA,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ext_client_media_folder (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    client_id UUID NOT NULL,
    kind TEXT NOT NULL,
    drive_folder_id TEXT NOT NULL,
    label TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ext_client_file (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    client_id UUID NOT NULL,
    category TEXT NOT NULL,
    variant TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    font_family TEXT NOT NULL DEFAULT '',
    font_weight INT NOT NULL DEFAULT 0,
    font_italic BOOLEAN NOT NULL DEFAULT false,
    storage_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ext_catalog_item (
    workspace_id UUID NOT NULL,
    client_id UUID NOT NULL,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    format TEXT NOT NULL,
    figma_node_id TEXT NOT NULL,
    preview_key TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
