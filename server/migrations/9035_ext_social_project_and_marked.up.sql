-- A connection can be tied to one project (client), so a flow cannot publish
-- another client's post on it. issue_marked_at records that the post's issue
-- was already moved to "published".
ALTER TABLE ext_social_connection ADD COLUMN project_id UUID;
ALTER TABLE ext_social_post ADD COLUMN issue_marked_at TIMESTAMPTZ;
-- Posts published before this status existed are left as they are.
UPDATE ext_social_post SET issue_marked_at = now() WHERE status = 'published';
