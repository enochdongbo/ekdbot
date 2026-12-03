CREATE TABLE chat_conversations (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    actor_id text NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 160),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chat_conversations_tenant_id_unique UNIQUE (tenant_id, id)
);

CREATE TABLE chat_messages (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    conversation_id text NOT NULL,
    role text NOT NULL CHECK (role IN ('user', 'assistant')),
    content text NOT NULL CHECK (char_length(content) <= 20000),
    status text NOT NULL CHECK (status IN ('pending', 'leased', 'completed', 'failed')),
    kind text CHECK (kind IN ('agent', 'speech')),
    audio_data bytea CHECK (audio_data IS NULL OR octet_length(audio_data) <= 2097152),
    audio_expires_at timestamptz,
    worker_id text,
    lease_until timestamptz,
    attempt_count smallint NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 3),
    request_id text,
    idempotency_key text,
    request_hash bytea CHECK (request_hash IS NULL OR octet_length(request_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chat_messages_role_kind CHECK (
        (role = 'user' AND kind IS NOT NULL AND idempotency_key IS NOT NULL AND request_hash IS NOT NULL)
        OR (role = 'assistant' AND kind IS NULL AND idempotency_key IS NULL AND request_hash IS NULL AND status = 'completed')
    ),
    CONSTRAINT chat_messages_audio_kind CHECK (
        (role = 'assistant' AND audio_data IS NULL)
        OR (role = 'user' AND kind = 'speech' AND audio_data IS NOT NULL)
        OR (role = 'user' AND kind = 'agent' AND audio_data IS NULL)
        OR (role = 'user' AND status = 'failed' AND audio_data IS NULL)
    ),
    CONSTRAINT chat_messages_conversation_fk
        FOREIGN KEY (tenant_id, conversation_id)
        REFERENCES chat_conversations (tenant_id, id)
        ON DELETE CASCADE,
    CONSTRAINT chat_messages_idempotency_unique UNIQUE (tenant_id, idempotency_key)
);

CREATE INDEX chat_conversations_tenant_updated
    ON chat_conversations (tenant_id, updated_at DESC, id DESC);

CREATE INDEX chat_messages_conversation_order
    ON chat_messages (tenant_id, conversation_id, created_at, id);

CREATE INDEX chat_messages_pending_jobs
    ON chat_messages (kind, created_at, id)
    WHERE role = 'user' AND status IN ('pending', 'leased');
