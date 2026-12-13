ALTER TABLE workbench_objects ADD COLUMN verification_pending INTEGER NOT NULL DEFAULT 0 CHECK (verification_pending IN (0, 1));
ALTER TABLE workbench_sync_runs ADD COLUMN pending_verification_count INTEGER CHECK (pending_verification_count >= 0);
