CREATE INDEX tasks_tenant_created_id_idx
    ON tasks (tenant_id, created_at DESC, id DESC)
