CREATE TABLE workbench_byok_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    endpoint TEXT NOT NULL,
    model TEXT NOT NULL,
    credential_ref TEXT NOT NULL
);
