CREATE TABLE task_approval_intents (
    task_id uuid NOT NULL REFERENCES pending_agent_tasks(id) ON DELETE CASCADE,
    request_id text NOT NULL CHECK (request_id <> ''),
    control_id uuid NOT NULL UNIQUE,
    edge_run_id varchar(128) NOT NULL CHECK (edge_run_id <> ''),
    edge_device_id uuid NOT NULL,
    target_id uuid,
    decided_by uuid NOT NULL,
    decision text NOT NULL CHECK (decision IN ('allow', 'deny')),
    reason text NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'applied')),
    decided_at timestamptz NOT NULL,
    applied_at timestamptz,
    PRIMARY KEY (task_id, request_id),
    CHECK ((state = 'applied') = (applied_at IS NOT NULL))
);
