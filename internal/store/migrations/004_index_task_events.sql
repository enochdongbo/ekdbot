CREATE INDEX task_events_tenant_task_time_idx
    ON task_events (tenant_id, task_id, occurred_at, id)
