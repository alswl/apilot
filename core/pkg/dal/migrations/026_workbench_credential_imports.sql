CREATE TABLE workbench_credential_imports (
    family TEXT NOT NULL CHECK (family IN ('byok', 'github', 'github-issues')),
    credential_ref TEXT NOT NULL,
    PRIMARY KEY (family, credential_ref)
);

INSERT INTO workbench_credential_imports
SELECT 'byok', credential_ref FROM workbench_byok_config
WHERE credential_ref <> '' AND config_version <> '';

INSERT INTO workbench_credential_imports
SELECT DISTINCT 'github', credential_ref FROM workbench_github_connections
WHERE credential_ref <> '';

INSERT INTO workbench_credential_imports
SELECT DISTINCT 'github-issues', account_ref FROM workbench_connector_connections
WHERE connector_id = 'github-issues' AND endpoint_ref = 'github.com'
  AND auth_state = 'authorized' AND account_ref <> '';
