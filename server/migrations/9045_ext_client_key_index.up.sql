CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_client_key_idx ON ext_client (key_hash) WHERE key_hash IS NOT NULL;
