-- FORK: besides approving or asking for changes, a client can reject a post.
ALTER TABLE ext_client_approval
    DROP CONSTRAINT IF EXISTS ext_client_approval_status_check,
    ADD CONSTRAINT ext_client_approval_status_check
        CHECK (status IN ('pending', 'approved', 'changes_requested', 'rejected', 'cancelled'));
