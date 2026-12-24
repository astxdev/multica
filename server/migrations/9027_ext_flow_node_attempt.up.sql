-- Attempts already made at a node that is retried automatically.
ALTER TABLE ext_flow_node_run ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0;
