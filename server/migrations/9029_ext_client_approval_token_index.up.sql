CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_ext_client_approval_token ON ext_client_approval (token_hash);
