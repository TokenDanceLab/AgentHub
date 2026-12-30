BEGIN IMMEDIATE;

CREATE TABLE repos (
  repo_id TEXT PRIMARY KEY,
  root_path TEXT NOT NULL UNIQUE CHECK(length(root_path)>0),
  default_branch TEXT NOT NULL CHECK(length(default_branch)>0),
  state TEXT NOT NULL CHECK(state IN ('active','archived')),
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE works (
  work_id TEXT PRIMARY KEY,
  repo_id TEXT NOT NULL REFERENCES repos(repo_id),
  title TEXT NOT NULL CHECK(length(title)>0),
  goal TEXT NOT NULL,
  adapter_kind TEXT NOT NULL DEFAULT 'git' CHECK(adapter_kind IN ('git','artifact')),
  worktree_path TEXT NOT NULL UNIQUE CHECK(length(worktree_path)>0),
  branch_name TEXT NOT NULL CHECK(length(branch_name)>0),
  base_commit TEXT NOT NULL CHECK(length(base_commit)>0),
  target_branch TEXT NOT NULL CHECK(length(target_branch)>0),
  state TEXT NOT NULL CHECK(state IN ('open','delivered','archived')),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX works_list ON works(repo_id, state, updated_at DESC, work_id);

CREATE TABLE runs (
  run_id TEXT PRIMARY KEY,
  work_id TEXT NOT NULL REFERENCES works(work_id),
  attempt INTEGER NOT NULL CHECK(attempt>0),
  kind TEXT NOT NULL CHECK(kind IN ('agent','check')),
  harness_id TEXT NOT NULL CHECK(length(harness_id)>0),
  instruction TEXT NOT NULL DEFAULT '',
  harness_session_ref TEXT,
  process_scope_json TEXT CHECK(process_scope_json IS NULL OR json_valid(process_scope_json)),
  state TEXT NOT NULL CHECK(state IN (
    'queued','running','waiting_interaction',
    'completed','failed','cancelled','interrupted'
  )),
  resource_state TEXT NOT NULL CHECK(resource_state IN ('active','draining','quiescent')),
  created_at INTEGER NOT NULL,
  started_at INTEGER,
  finished_at INTEGER,
  error_code TEXT,
  error_message TEXT,
  UNIQUE(work_id, attempt),
  UNIQUE(run_id, work_id),
  CHECK((state IN ('queued','running','waiting_interaction'))=(finished_at IS NULL)),
  CHECK((resource_state='active')=(finished_at IS NULL)),
  CHECK(state NOT IN ('running','waiting_interaction') OR started_at IS NOT NULL),
  CHECK(state<>'queued' OR started_at IS NULL)
) STRICT;
-- 单仓多 Work 自由并行；单个 Work 同时仅允许一个未静默的 agent 写运行；多个 check 可并发执行
CREATE UNIQUE INDEX runs_writer_lock ON runs(work_id)
  WHERE kind='agent' AND resource_state<>'quiescent';
CREATE INDEX runs_recovery ON runs(resource_state, run_id, work_id, state);

CREATE TABLE interactions (
  interaction_id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL REFERENCES runs(run_id),
  request_id TEXT NOT NULL CHECK(length(request_id)>0),
  kind TEXT NOT NULL CHECK(kind IN ('permission','clarification')),
  tier TEXT NOT NULL CHECK(tier IN ('T1','T2')),
  scope_key TEXT NOT NULL DEFAULT '',
  action_summary TEXT NOT NULL CHECK(length(action_summary)>0),
  payload_json TEXT NOT NULL CHECK(json_valid(payload_json)),
  state TEXT NOT NULL CHECK(state IN (
    'pending','approved_once','approved_for_run','answered',
    'rejected','cancelled','expired','rejected_on_recovery'
  )),
  decision_json TEXT CHECK(decision_json IS NULL OR json_valid(decision_json)),
  created_at INTEGER NOT NULL,
  decided_at INTEGER,
  UNIQUE(run_id, request_id),
  CHECK((state='pending')=(decided_at IS NULL) AND (state='pending')=(decision_json IS NULL)),
  CHECK(state NOT IN ('approved_once','approved_for_run') OR kind='permission'),
  CHECK(state<>'approved_for_run' OR (tier='T1' AND length(scope_key)>0)),
  CHECK(state<>'answered' OR kind='clarification')
) STRICT;
CREATE INDEX interactions_queue ON interactions(state, run_id, interaction_id);
CREATE INDEX interactions_run_grants ON interactions(run_id, scope_key)
  WHERE state='approved_for_run';

CREATE TABLE revisions (
  revision_id TEXT PRIMARY KEY,
  work_id TEXT NOT NULL REFERENCES works(work_id),
  seq INTEGER NOT NULL CHECK(seq>0),
  parent_revision_id TEXT,
  source TEXT NOT NULL CHECK(source IN ('run','submit','sync_base')),
  source_run_id TEXT REFERENCES runs(run_id),
  base_commit TEXT NOT NULL CHECK(length(base_commit)>0),
  head_commit TEXT NOT NULL CHECK(length(head_commit)>0),
  content_digest TEXT NOT NULL CHECK(length(content_digest)=64 AND content_digest NOT GLOB '*[^0-9a-f]*'),
  diff_summary_json TEXT NOT NULL CHECK(json_valid(diff_summary_json)),
  state TEXT NOT NULL CHECK(state IN (
    'draft','verified','check_failed','approved','rejected','delivered','stale'
  )),
  created_at INTEGER NOT NULL,
  UNIQUE(work_id, seq),
  UNIQUE(work_id, revision_id),
  UNIQUE(revision_id, content_digest),
  FOREIGN KEY(work_id, parent_revision_id) REFERENCES revisions(work_id, revision_id),
  CHECK((seq=1)=(parent_revision_id IS NULL) AND parent_revision_id IS NOT revision_id)
) STRICT;
-- 仅允许一个活动候选；已交付（delivered）版本永久冻结，不因新迭代被污染为 stale
CREATE UNIQUE INDEX revisions_active ON revisions(work_id)
  WHERE state NOT IN ('stale','delivered');
CREATE TRIGGER revisions_frozen BEFORE UPDATE OF revision_id, work_id, seq, parent_revision_id,
  source, source_run_id, base_commit, head_commit, content_digest, diff_summary_json, created_at ON revisions
BEGIN SELECT RAISE(ABORT,'IMMUTABLE_REVISION'); END;
CREATE TRIGGER revisions_no_delete BEFORE DELETE ON revisions
BEGIN SELECT RAISE(ABORT,'IMMUTABLE_REVISION'); END;

CREATE TABLE checks (
  check_id TEXT PRIMARY KEY,
  revision_id TEXT NOT NULL,
  content_digest TEXT NOT NULL,
  run_id TEXT UNIQUE REFERENCES runs(run_id),
  check_name TEXT NOT NULL CHECK(length(check_name)>0),
  command_digest TEXT NOT NULL CHECK(length(command_digest)=64 AND command_digest NOT GLOB '*[^0-9a-f]*'),
  status TEXT NOT NULL CHECK(status IN ('queued','running','passed','failed','cancelled','interrupted')),
  exit_code INTEGER,
  evidence_json TEXT NOT NULL CHECK(json_valid(evidence_json)),
  stale INTEGER NOT NULL DEFAULT 0 CHECK(stale IN (0,1)),
  started_at INTEGER,
  finished_at INTEGER,
  FOREIGN KEY(revision_id, content_digest) REFERENCES revisions(revision_id, content_digest),
  CHECK((status IN ('queued','running'))=(finished_at IS NULL)),
  CHECK(status<>'running' OR started_at IS NOT NULL),
  CHECK(status<>'passed' OR (started_at IS NOT NULL AND exit_code IS 0))
) STRICT;
CREATE UNIQUE INDEX checks_current ON checks(revision_id, check_name) WHERE stale=0;
CREATE INDEX checks_unfinished ON checks(status, check_id, revision_id);

CREATE TABLE decisions (
  decision_id TEXT PRIMARY KEY,
  revision_id TEXT NOT NULL,
  content_digest TEXT NOT NULL,
  target_digest TEXT NOT NULL CHECK(length(target_digest)=64 AND target_digest NOT GLOB '*[^0-9a-f]*'),
  verdict TEXT NOT NULL CHECK(verdict IN ('accept','reject')),
  comment TEXT NOT NULL DEFAULT '',
  stale INTEGER NOT NULL DEFAULT 0 CHECK(stale IN (0,1)),
  decided_at INTEGER NOT NULL,
  FOREIGN KEY(revision_id, content_digest) REFERENCES revisions(revision_id, content_digest),
  UNIQUE(decision_id, revision_id, content_digest, target_digest)
) STRICT;
CREATE UNIQUE INDEX decisions_current ON decisions(revision_id) WHERE stale=0;

CREATE TABLE deliveries (
  delivery_id TEXT PRIMARY KEY,
  work_id TEXT NOT NULL REFERENCES works(work_id),
  revision_id TEXT NOT NULL,
  content_digest TEXT NOT NULL,
  decision_id TEXT NOT NULL,
  mode TEXT NOT NULL CHECK(mode IN ('branch','local_apply')),
  target_digest TEXT NOT NULL CHECK(length(target_digest)=64 AND target_digest NOT GLOB '*[^0-9a-f]*'),
  target_key TEXT NOT NULL CHECK(length(target_key)>0),
  target_spec_json TEXT NOT NULL CHECK(json_valid(target_spec_json)),
  idempotency_key TEXT NOT NULL UNIQUE CHECK(length(idempotency_key)>0),
  state TEXT NOT NULL CHECK(state IN ('planned','committing','committed','failed','uncertain')),
  receipt_json TEXT CHECK(receipt_json IS NULL OR (json_valid(receipt_json) AND json_type(receipt_json)='object')),
  error_code TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  FOREIGN KEY(revision_id, content_digest) REFERENCES revisions(revision_id, content_digest),
  FOREIGN KEY(decision_id, revision_id, content_digest, target_digest)
    REFERENCES decisions(decision_id, revision_id, content_digest, target_digest),
  CHECK(state<>'committed' OR receipt_json IS NOT NULL),
  CHECK((state IN ('failed','uncertain'))=(error_code IS NOT NULL))
) STRICT;
CREATE UNIQUE INDEX deliveries_target ON deliveries(target_key)
  WHERE state IN ('planned','committing','uncertain');
CREATE UNIQUE INDEX deliveries_once ON deliveries(decision_id) WHERE state<>'failed';
CREATE INDEX deliveries_recovery ON deliveries(state, delivery_id, revision_id, target_key);
CREATE TRIGGER deliveries_frozen BEFORE UPDATE OF delivery_id, work_id, revision_id, content_digest,
  decision_id, mode, target_digest, target_key, target_spec_json, idempotency_key, created_at ON deliveries
BEGIN SELECT RAISE(ABORT,'IMMUTABLE_DELIVERY'); END;

CREATE TABLE events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  work_id TEXT REFERENCES works(work_id),
  run_id TEXT,
  event_type TEXT NOT NULL CHECK(length(event_type)>0),
  payload_json TEXT NOT NULL CHECK(json_valid(payload_json)),
  created_at INTEGER NOT NULL,
  CHECK(run_id IS NULL OR work_id IS NOT NULL),
  FOREIGN KEY(run_id, work_id) REFERENCES runs(run_id, work_id)
) STRICT;
CREATE INDEX events_work ON events(work_id, seq);
CREATE TRIGGER events_no_update BEFORE UPDATE ON events BEGIN SELECT RAISE(ABORT,'APPEND_ONLY'); END;
CREATE TRIGGER events_no_delete BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT,'APPEND_ONLY'); END;

PRAGMA user_version=1;
COMMIT;
