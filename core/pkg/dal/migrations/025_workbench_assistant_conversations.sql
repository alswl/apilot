CREATE TABLE workbench_assistant_conversations (
    id TEXT PRIMARY KEY,
    context TEXT NOT NULL CHECK (context IN ('workbench', 'task')),
    task_id TEXT NOT NULL,
    connection_id TEXT NOT NULL,
    source_kind TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 0,
    title TEXT NOT NULL DEFAULT '',
    title_state TEXT NOT NULL DEFAULT 'unattempted' CHECK (title_state IN ('unattempted','claimed','done')),
    updated_at INTEGER NOT NULL,
    CHECK ((context = 'workbench' AND task_id = '' AND connection_id = '' AND source_kind = '') OR
           (context = 'task' AND task_id <> '' AND connection_id <> '' AND source_kind <> ''))
);

CREATE INDEX workbench_assistant_conversations_scope
ON workbench_assistant_conversations(context, task_id, connection_id, source_kind, updated_at DESC, id);

CREATE TABLE workbench_assistant_turns (
    conversation_id TEXT NOT NULL REFERENCES workbench_assistant_conversations(id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL,
    question TEXT NOT NULL,
    reply TEXT NOT NULL,
    PRIMARY KEY (conversation_id, sequence)
);

CREATE TABLE workbench_assistant_requests (
    conversation_id TEXT NOT NULL REFERENCES workbench_assistant_conversations(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','cancelled','interrupted')),
    code TEXT NOT NULL DEFAULT '',
    lease_until INTEGER NOT NULL,
    PRIMARY KEY (conversation_id, request_id),
    UNIQUE (conversation_id, revision)
);

CREATE UNIQUE INDEX workbench_assistant_requests_running ON workbench_assistant_requests(conversation_id)
WHERE status = 'running';
