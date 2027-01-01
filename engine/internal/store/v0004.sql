CREATE TABLE IF NOT EXISTS run_items (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  thread_id TEXT NOT NULL REFERENCES threads(thread_id) ON DELETE CASCADE,
  item_id TEXT NOT NULL CHECK(length(item_id)>0),
  position INTEGER NOT NULL CHECK(position>0),
  update_seq INTEGER NOT NULL DEFAULT 0 CHECK(update_seq>=0),
  kind TEXT NOT NULL CHECK(kind IN ('reasoning','tool','message','notice','plan','usage')),
  status TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  tool_kind TEXT NOT NULL DEFAULT '',
  command TEXT NOT NULL DEFAULT '',
  paths_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(paths_json)),
  text TEXT NOT NULL DEFAULT '',
  output_preview TEXT NOT NULL DEFAULT '',
  plan_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(plan_json)),
  usage_json TEXT NOT NULL DEFAULT 'null' CHECK(json_valid(usage_json)),
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(run_id, item_id)
) STRICT;
CREATE INDEX IF NOT EXISTS idx_run_items_thread_pos ON run_items(thread_id, run_id, position);
CREATE INDEX IF NOT EXISTS idx_run_items_run_pos ON run_items(run_id, position);

INSERT OR IGNORE INTO run_items(
  run_id, thread_id, item_id, position, update_seq, kind, status, title, tool_kind,
  command, paths_json, text, output_preview, plan_json, usage_json, started_at, finished_at)
SELECT
  o.run_id,
  r.thread_id,
  CASE WHEN length(coalesce(json_extract(j.value,'$.item_id'),''))>0
       THEN json_extract(j.value,'$.item_id')
       ELSE 'legacy:' || j.key END,
  j.key + 1,
  max(coalesce(CAST(json_extract(j.value,'$.seq') AS INTEGER), 0), 0),
  json_extract(j.value,'$.kind'),
  coalesce(json_extract(j.value,'$.status'),''),
  coalesce(json_extract(j.value,'$.title'),''),
  coalesce(json_extract(j.value,'$.tool_kind'),''),
  coalesce(json_extract(j.value,'$.command'),''),
  CASE WHEN json_type(json_extract(j.value,'$.paths'))='array'
       THEN json_extract(j.value,'$.paths') ELSE '[]' END,
  coalesce(json_extract(j.value,'$.text'),''),
  coalesce(json_extract(j.value,'$.output_preview'),''),
  CASE WHEN json_type(json_extract(j.value,'$.plan_entries'))='array'
       THEN json_extract(j.value,'$.plan_entries') ELSE '[]' END,
  CASE WHEN json_type(json_extract(j.value,'$.usage'))='object'
       THEN json_extract(j.value,'$.usage') ELSE 'null' END,
  coalesce(CAST(json_extract(j.value,'$.started_at') AS INTEGER), 0),
  coalesce(CAST(json_extract(j.value,'$.finished_at') AS INTEGER), 0)
FROM run_outputs o
JOIN runs r ON r.run_id = o.run_id
JOIN json_each(o.items_json) j
WHERE json_type(o.items_json)='array'
  AND json_type(j.value)='object'
  AND json_extract(j.value,'$.kind') IN ('reasoning','tool','message','notice','plan','usage');
