-- How much of the server's Claude subscription was used (FORK). The host probe
-- (deploy/ext/claude-limit.sh) appends one reading per window. The account
-- belongs to the whole server, hence no workspace_id. No foreign keys, per
-- house rule.
CREATE TABLE IF NOT EXISTS ext_claude_limit (
    limit_window TEXT NOT NULL,   -- 'five_hour' or 'seven_day'
    measured_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    utilization REAL NOT NULL,    -- 0 to 1
    resets_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (limit_window, measured_at)
);

-- What a workspace pays a month and how much of it is used outside Multica.
CREATE TABLE IF NOT EXISTS ext_subscription (
    workspace_id UUID PRIMARY KEY,
    monthly_price NUMERIC(10, 2) NOT NULL,
    outside_percent INT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
