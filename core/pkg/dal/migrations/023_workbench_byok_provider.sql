ALTER TABLE workbench_byok_config ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE workbench_byok_config ADD COLUMN token_limit_field TEXT NOT NULL DEFAULT '';
