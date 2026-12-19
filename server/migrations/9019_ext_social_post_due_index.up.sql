CREATE INDEX CONCURRENTLY IF NOT EXISTS ext_social_post_due_idx ON ext_social_post (next_attempt_at) WHERE status = 'queued';
