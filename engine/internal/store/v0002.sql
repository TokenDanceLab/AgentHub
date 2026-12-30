BEGIN IMMEDIATE;

-- v1 recorded every ACP session ID, even if initialize denied loading.
-- Keep these IDs for history, but require a negotiated binding for reuse.
ALTER TABLE runs ADD COLUMN session_resumable INTEGER NOT NULL DEFAULT 0
  CHECK(session_resumable IN (0,1) AND (session_resumable=0 OR harness_session_ref IS NOT NULL));

CREATE TABLE run_outputs (
  run_id TEXT PRIMARY KEY REFERENCES runs(run_id),
  content TEXT NOT NULL CHECK(octet_length(content)<=262144),
  truncated INTEGER NOT NULL CHECK(truncated IN (0,1)),
  next_cursor INTEGER CHECK(next_cursor>0)
) STRICT;

PRAGMA user_version=2;
COMMIT;
