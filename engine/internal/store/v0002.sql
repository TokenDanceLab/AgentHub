BEGIN IMMEDIATE;

CREATE TABLE run_outputs (
  run_id TEXT PRIMARY KEY REFERENCES runs(run_id),
  content TEXT NOT NULL CHECK(octet_length(content)<=262144),
  truncated INTEGER NOT NULL CHECK(truncated IN (0,1)),
  next_cursor INTEGER CHECK(next_cursor>0)
) STRICT;

PRAGMA user_version=2;
COMMIT;
