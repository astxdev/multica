CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ext_client_approval_batch ON ext_client_approval (batch_hash) WHERE batch_hash IS NOT NULL;
