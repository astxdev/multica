-- FORK: e-mail notifications when a flow run finishes.
ALTER TABLE ext_flow
  ADD COLUMN IF NOT EXISTS notify_on_success BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN IF NOT EXISTS notify_on_failure BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN IF NOT EXISTS notify_recipients UUID[] NOT NULL DEFAULT '{}',
  -- Runs that finished before notifications were turned on are never reported.
  ADD COLUMN IF NOT EXISTS notify_since TIMESTAMPTZ;

ALTER TABLE ext_flow_run
  -- completed_at of the outcome the columns below refer to: a retried run that
  -- finishes again is a new outcome.
  ADD COLUMN IF NOT EXISTS notify_for TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS notify_done BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN IF NOT EXISTS notify_attempts INT NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS notify_next_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS notify_sent UUID[] NOT NULL DEFAULT '{}';
