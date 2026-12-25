-- Links that cover several posts share a batch hash (FORK).
ALTER TABLE ext_client_approval ADD COLUMN IF NOT EXISTS batch_hash TEXT;
