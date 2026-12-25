-- Fork status "published": the post is live on the social networks. It comes
-- after "done" and counts as finished everywhere "done" does.
--
-- Same pattern as 306/307: widen NOT VALID here and VALIDATE in the next file,
-- so issue is only locked briefly. When merging the upstream, a later upstream
-- migration that rebuilds issue_status_check must keep this value.
ALTER TABLE issue DROP CONSTRAINT IF EXISTS issue_status_check;
ALTER TABLE issue ADD CONSTRAINT issue_status_check
    CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review_internal', 'in_review', 'done', 'published', 'blocked', 'cancelled'))
    NOT VALID;
