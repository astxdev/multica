CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_service_webhook_idx ON ext_service (webhook_token_hash) WHERE webhook_token_hash IS NOT NULL;
