CREATE TABLE task_events (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    task_id text NOT NULL,
    actor_id text NOT NULL,
    request_id text NOT NULL,
    event_type text NOT NULL CHECK (event_type = 'task.created'),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT task_events_task_fk
        FOREIGN KEY (tenant_id, task_id)
        REFERENCES tasks (tenant_id, id)
        ON DELETE RESTRICT
)
