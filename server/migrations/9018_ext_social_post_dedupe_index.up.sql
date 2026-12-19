CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_social_post_dedupe_idx ON ext_social_post (run_id, issue_id, platform);
