ALTER TABLE ext_flow_run
  DROP COLUMN IF EXISTS notify_for, DROP COLUMN IF EXISTS notify_done, DROP COLUMN IF EXISTS notify_attempts,
  DROP COLUMN IF EXISTS notify_next_at, DROP COLUMN IF EXISTS notify_sent;
ALTER TABLE ext_flow
  DROP COLUMN IF EXISTS notify_on_success, DROP COLUMN IF EXISTS notify_on_failure,
  DROP COLUMN IF EXISTS notify_recipients, DROP COLUMN IF EXISTS notify_since;
