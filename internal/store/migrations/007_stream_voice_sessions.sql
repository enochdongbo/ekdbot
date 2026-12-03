ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_content_check;
ALTER TABLE chat_messages
    ADD CONSTRAINT chat_messages_content_length
    CHECK (char_length(content) <= 100000);

CREATE TABLE chat_voice_sessions (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    actor_id text NOT NULL,
    conversation_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('recording', 'finalizing', 'completed', 'failed', 'cancelled')),
    transcript text NOT NULL DEFAULT '' CHECK (char_length(transcript) <= 100000),
    last_sequence integer NOT NULL DEFAULT -1 CHECK (last_sequence BETWEEN -1 AND 359),
    final_sequence integer CHECK (final_sequence BETWEEN 0 AND 359),
    message_id text REFERENCES chat_messages(id),
    request_id text NOT NULL,
    finish_request_id text,
    idempotency_key text NOT NULL,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chat_voice_sessions_tenant_id_unique UNIQUE (tenant_id, id),
    CONSTRAINT chat_voice_sessions_idempotency_unique UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT chat_voice_sessions_final_sequence CHECK (
        (status IN ('recording', 'cancelled') AND final_sequence IS NULL)
        OR (status IN ('finalizing', 'completed') AND final_sequence IS NOT NULL)
        OR status = 'failed'
    ),
    CONSTRAINT chat_voice_sessions_conversation_fk
        FOREIGN KEY (tenant_id, conversation_id)
        REFERENCES chat_conversations (tenant_id, id)
        ON DELETE CASCADE
);

CREATE TABLE chat_voice_chunks (
    tenant_id text NOT NULL,
    session_id text NOT NULL,
    sequence integer NOT NULL CHECK (sequence BETWEEN 0 AND 359),
    audio_data bytea CHECK (audio_data IS NULL OR octet_length(audio_data) <= 262144),
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    status text NOT NULL CHECK (status IN ('pending', 'leased', 'completed', 'failed')),
    worker_id text,
    lease_until timestamptz,
    attempt_count smallint NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 3),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, sequence),
    CONSTRAINT chat_voice_chunks_audio_status CHECK (
        (status IN ('pending', 'leased') AND audio_data IS NOT NULL)
        OR (status IN ('completed', 'failed') AND audio_data IS NULL)
    ),
    CONSTRAINT chat_voice_chunks_session_fk
        FOREIGN KEY (tenant_id, session_id)
        REFERENCES chat_voice_sessions (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX chat_voice_sessions_expiry
    ON chat_voice_sessions (tenant_id, expires_at)
    WHERE status IN ('recording', 'finalizing');

CREATE INDEX chat_voice_chunks_pending
    ON chat_voice_chunks (tenant_id, created_at, session_id, sequence)
    WHERE status IN ('pending', 'leased');

CREATE TABLE chat_worker_presence (
    tenant_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('agent', 'speech')),
    worker_id text NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, kind, worker_id)
);

CREATE INDEX chat_worker_presence_recent
    ON chat_worker_presence (tenant_id, kind, last_seen_at DESC);
