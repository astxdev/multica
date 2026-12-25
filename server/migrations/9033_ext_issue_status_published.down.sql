-- Published issues go back to done before the check is narrowed.
UPDATE issue SET status = 'done' WHERE status = 'published';
ALTER TABLE issue DROP CONSTRAINT IF EXISTS issue_status_check;
ALTER TABLE issue ADD CONSTRAINT issue_status_check
    CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review_internal', 'in_review', 'done', 'blocked', 'cancelled'))
    NOT VALID;
ALTER TABLE issue VALIDATE CONSTRAINT issue_status_check;
