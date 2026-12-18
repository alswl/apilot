CREATE TABLE workbench_usage_model_requests (
  id TEXT PRIMARY KEY,
  started_at_ms INTEGER NOT NULL,
  finished_at_ms INTEGER,
  provider TEXT NOT NULL CHECK (provider <> ''),
  model TEXT NOT NULL CHECK (model <> ''),
  purpose TEXT NOT NULL CHECK (purpose IN ('assistant_reply','assistant_title','short_intent','task_state')),
  conversation_id TEXT REFERENCES workbench_assistant_conversations(id) ON DELETE SET NULL,
  had_conversation INTEGER NOT NULL CHECK (had_conversation IN (0,1)),
  dispatch TEXT NOT NULL CHECK (dispatch IN ('pending','confirmed','not_sent','unknown')),
  outcome TEXT CHECK (outcome IN ('success','failed','cancelled','interrupted')),
  input_tokens INTEGER CHECK (input_tokens >= 0),
  output_tokens INTEGER CHECK (output_tokens >= 0),
  CHECK (conversation_id IS NULL OR had_conversation = 1),
  CHECK (dispatch = 'confirmed' OR (input_tokens IS NULL AND output_tokens IS NULL))
);
CREATE INDEX workbench_usage_model_requests_started ON workbench_usage_model_requests(started_at_ms);
CREATE INDEX workbench_usage_model_requests_session_started
  ON workbench_usage_model_requests(conversation_id, started_at_ms);
CREATE TABLE workbench_usage_coverage (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  model_capture_since_ms INTEGER NOT NULL
);
INSERT INTO workbench_usage_coverage VALUES (1, CAST(unixepoch('subsec') * 1000 AS INTEGER));
