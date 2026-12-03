CREATE TABLE tasks (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    idempotency_key text NOT NULL,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 160),
    description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 20000),
    status text NOT NULL DEFAULT 'pending' CHECK (status = 'pending'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tasks_tenant_id_unique UNIQUE (tenant_id, id),
    CONSTRAINT tasks_idempotency_unique UNIQUE (tenant_id, idempotency_key)
)
