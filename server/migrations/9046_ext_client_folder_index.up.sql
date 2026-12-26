CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_client_media_folder_idx ON ext_client_media_folder (client_id, drive_folder_id, kind);
