UPDATE ext_client_approval SET status = 'changes_requested' WHERE status = 'rejected';
ALTER TABLE ext_client_approval
    DROP CONSTRAINT IF EXISTS ext_client_approval_status_check,
    ADD CONSTRAINT ext_client_approval_status_check
        CHECK (status IN ('pending', 'approved', 'changes_requested', 'cancelled'));
