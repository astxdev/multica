CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_agent_version_number_idx ON ext_agent_version (agent_id, version);
