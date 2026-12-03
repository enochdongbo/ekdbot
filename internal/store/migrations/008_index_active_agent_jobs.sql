CREATE INDEX chat_messages_active_agent_jobs_by_tenant
    ON chat_messages (tenant_id)
    WHERE role = 'user' AND kind = 'agent' AND status IN ('pending', 'leased');
