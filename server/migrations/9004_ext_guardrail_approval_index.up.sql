CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_guardrail_event_approval_idx ON ext_guardrail_event (task_id, fingerprint) WHERE status <> 'blocked';
