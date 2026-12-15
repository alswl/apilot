ALTER TABLE workbench_byok_config ADD COLUMN config_version TEXT NOT NULL DEFAULT '';
UPDATE workbench_byok_config SET config_version = lower(hex(randomblob(16))) WHERE credential_ref <> '';
