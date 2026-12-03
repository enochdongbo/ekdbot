package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
	"ekdbot/control-plane/internal/task"
)

func (s *Postgres) CreateMessage(
	ctx context.Context,
	tenantID string,
	actorID string,
	requestID string,
	idempotencyKey string,
	input chat.CreateInput,
	requestHash [32]byte,
) (chat.Conversation, chat.Message, bool, error) {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("begin chat transaction: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	existingConversation, existingMessage, existingHash, replayErr := readIdempotentMessage(ctx, transaction, tenantID, idempotencyKey)
	if replayErr == nil {
		if !bytes.Equal(existingHash, requestHash[:]) {
			return chat.Conversation{}, chat.Message{}, false, chat.ErrIdempotencyConflict
		}
		if err := transaction.Commit(ctx); err != nil {
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("commit chat idempotent replay: %w", err)
		}
		return existingConversation, existingMessage, true, nil
	}
	if !errors.Is(replayErr, pgx.ErrNoRows) {
		return chat.Conversation{}, chat.Message{}, false, replayErr
	}

	if input.ConversationID != "" {
		if _, err := scanConversation(transaction.QueryRow(ctx, `
			SELECT id, title, created_at, updated_at
			FROM chat_conversations
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, input.ConversationID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return chat.Conversation{}, chat.Message{}, false, chat.ErrNotFound
			}
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("get chat conversation: %w", err)
		}
	}

	conversationID := input.ConversationID
	if conversationID == "" {
		conversationID, err = ident.NewUUID()
		if err != nil {
			return chat.Conversation{}, chat.Message{}, false, err
		}
		title := conversationTitle(input)
		_, err = transaction.Exec(ctx, `
			INSERT INTO chat_conversations (id, tenant_id, actor_id, title)
			VALUES ($1, $2, $3, $4)
		`, conversationID, tenantID, actorID, title)
		if err != nil {
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("create chat conversation: %w", err)
		}
	}

	messageID, err := ident.NewUUID()
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, err
	}
	kind := chat.KindAgent
	content := input.Content
	status := chat.StatusPending
	var audioData []byte
	if len(input.Audio) > 0 {
		kind = chat.KindSpeech
		content = ""
		audioData = input.Audio
	}
	if kind == chat.KindAgent {
		if _, err := transaction.Exec(ctx, `SELECT pg_advisory_xact_lock(91731, hashtext($1))`, tenantID); err != nil {
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("lock tenant agent queue: %w", err)
		}
		_, _, _, replayErr = readIdempotentMessage(ctx, transaction, tenantID, idempotencyKey)
		if replayErr == nil {
			if err := transaction.Rollback(ctx); err != nil {
				return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("rollback concurrent chat replay: %w", err)
			}
			return s.readIdempotentReplay(ctx, tenantID, idempotencyKey, requestHash)
		}
		if !errors.Is(replayErr, pgx.ErrNoRows) {
			return chat.Conversation{}, chat.Message{}, false, replayErr
		}
		var activeJobs int
		if err := transaction.QueryRow(ctx, `
			SELECT count(*)
			FROM chat_messages
			WHERE tenant_id = $1 AND role = 'user' AND kind = 'agent'
			  AND status IN ('pending', 'leased')
		`, tenantID).Scan(&activeJobs); err != nil {
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("count active agent jobs: %w", err)
		}
		if activeJobs >= chat.MaxPendingAgentJobs {
			return chat.Conversation{}, chat.Message{}, false, chat.ErrAgentQueueFull
		}
	}

	message, err := scanMessage(transaction.QueryRow(ctx, `
		INSERT INTO chat_messages (
			id, tenant_id, conversation_id, role, content, status, kind,
			audio_data, audio_expires_at, request_id, idempotency_key, request_hash
		) VALUES ($1, $2, $3, 'user', $4, $5, $6, $7,
		          CASE WHEN $6 = 'speech' THEN now() + interval '24 hours' ELSE NULL END,
		          $8, $9, $10)
		ON CONFLICT (tenant_id, idempotency_key) DO NOTHING
		RETURNING id, conversation_id, role, content, status, created_at, updated_at
	`, messageID, tenantID, conversationID, content, status, kind, audioData, requestID, idempotencyKey, requestHash[:]))
	if errors.Is(err, pgx.ErrNoRows) {
		if err := transaction.Rollback(ctx); err != nil {
			return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("rollback concurrent chat replay: %w", err)
		}
		return s.readIdempotentReplay(ctx, tenantID, idempotencyKey, requestHash)
	}
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("insert chat message: %w", err)
	}

	if _, err := transaction.Exec(ctx, `
		UPDATE chat_conversations SET updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, conversationID); err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("update chat conversation: %w", err)
	}
	conversation, err := scanConversation(transaction.QueryRow(ctx, `
		SELECT id, title, created_at, updated_at
		FROM chat_conversations
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, conversationID))
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("read created chat conversation: %w", err)
	}
	if err := transaction.Commit(ctx); err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("commit chat message: %w", err)
	}
	return conversation, message, false, nil
}

func (s *Postgres) ListConversations(ctx context.Context, tenantID string, cursor *task.Cursor, limit int) ([]chat.Conversation, error) {
	if err := s.expireVoiceMessages(ctx, tenantID); err != nil {
		return nil, err
	}
	var rows pgx.Rows
	var err error
	if cursor == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id, title, created_at, updated_at
			FROM chat_conversations
			WHERE tenant_id = $1
			ORDER BY updated_at DESC, id DESC
			LIMIT $2
		`, tenantID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, title, created_at, updated_at
			FROM chat_conversations
			WHERE tenant_id = $1
			  AND (updated_at < $2 OR (updated_at = $2 AND id < $3))
			ORDER BY updated_at DESC, id DESC
			LIMIT $4
		`, tenantID, cursor.CreatedAt, cursor.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list chat conversations: %w", err)
	}
	defer rows.Close()

	results := make([]chat.Conversation, 0, limit)
	for rows.Next() {
		conversation, scanErr := scanConversation(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan chat conversation: %w", scanErr)
		}
		results = append(results, conversation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat conversations: %w", err)
	}
	return results, nil
}

func (s *Postgres) GetConversation(ctx context.Context, tenantID, id string) (chat.Conversation, error) {
	if err := s.expireVoiceMessages(ctx, tenantID); err != nil {
		return chat.Conversation{}, err
	}
	conversation, err := scanConversation(s.pool.QueryRow(ctx, `
		SELECT id, title, created_at, updated_at
		FROM chat_conversations
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Conversation{}, chat.ErrNotFound
	}
	if err != nil {
		return chat.Conversation{}, fmt.Errorf("get chat conversation: %w", err)
	}
	return conversation, nil
}

func (s *Postgres) ListMessages(ctx context.Context, tenantID, conversationID string, cursor *task.Cursor, limit int) ([]chat.Message, error) {
	if err := s.expireVoiceMessages(ctx, tenantID); err != nil {
		return nil, err
	}
	var rows pgx.Rows
	var err error
	if cursor == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id, conversation_id, role, content, status, created_at, updated_at
			FROM chat_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			ORDER BY created_at DESC, id DESC
			LIMIT $3
		`, tenantID, conversationID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, conversation_id, role, content, status, created_at, updated_at
			FROM chat_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND (created_at < $3 OR (created_at = $3 AND id < $4))
			ORDER BY created_at DESC, id DESC
			LIMIT $5
		`, tenantID, conversationID, cursor.CreatedAt, cursor.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	defer rows.Close()

	results := make([]chat.Message, 0, limit)
	for rows.Next() {
		message, scanErr := scanMessage(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan chat message: %w", scanErr)
		}
		results = append(results, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat messages: %w", err)
	}
	for left, right := 0, len(results)-1; left < right; left, right = left+1, right-1 {
		results[left], results[right] = results[right], results[left]
	}
	return results, nil
}

func (s *Postgres) expireVoiceMessages(ctx context.Context, tenantID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chat_messages
		SET status = 'failed', audio_data = NULL, audio_expires_at = NULL,
		    worker_id = NULL, lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND role = 'user' AND kind = 'speech'
		  AND status IN ('pending', 'leased') AND audio_expires_at <= now()
	`, tenantID)
	if err != nil {
		return fmt.Errorf("expire old voice messages: %w", err)
	}
	return nil
}

func (s *Postgres) ClaimJob(ctx context.Context, tenantID, workerID, kind string, lease time.Duration) (chat.Job, bool, error) {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("begin chat job claim: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	_, err = transaction.Exec(ctx, `
		UPDATE chat_messages
		SET status = 'failed', audio_data = NULL, audio_expires_at = NULL,
		    worker_id = NULL, lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND role = 'user' AND kind = 'speech'
		  AND status IN ('pending', 'leased') AND audio_expires_at <= now()
	`, tenantID)
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("expire old voice jobs: %w", err)
	}
	_, err = transaction.Exec(ctx, `
		UPDATE chat_messages
		SET status = 'failed', audio_data = NULL, audio_expires_at = NULL,
		    worker_id = NULL, lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND role = 'user' AND status = 'leased'
		  AND lease_until < now() AND attempt_count >= 3
	`, tenantID)
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("expire exhausted chat jobs: %w", err)
	}

	var messageID, conversationID, content string
	var audio []byte
	err = transaction.QueryRow(ctx, `
		SELECT m.id, m.conversation_id, m.content, m.audio_data
		FROM chat_messages AS m
		JOIN chat_conversations AS c
		  ON c.tenant_id = m.tenant_id AND c.id = m.conversation_id
		WHERE m.tenant_id = $1 AND m.role = 'user' AND m.kind = $2
		  AND m.attempt_count < 3
		  AND (m.status = 'pending' OR (m.status = 'leased' AND m.lease_until < now()))
		  AND NOT EXISTS (
		      SELECT 1 FROM chat_messages AS active
		      WHERE active.tenant_id = m.tenant_id
		        AND active.conversation_id = m.conversation_id
		        AND active.role = 'user' AND active.status = 'leased'
		        AND active.lease_until >= now()
		        AND active.id <> m.id
		  )
		ORDER BY m.created_at, m.id
		LIMIT 1
		FOR UPDATE OF m, c SKIP LOCKED
	`, tenantID, kind).Scan(&messageID, &conversationID, &content, &audio)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := transaction.Commit(ctx); err != nil {
			return chat.Job{}, false, fmt.Errorf("commit empty chat job claim: %w", err)
		}
		return chat.Job{}, false, nil
	}
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("select chat job: %w", err)
	}

	_, err = transaction.Exec(ctx, `
		UPDATE chat_messages
		SET status = 'leased', worker_id = $3, lease_until = now() + ($4 * interval '1 second'),
		    attempt_count = attempt_count + 1, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, messageID, workerID, lease.Seconds())
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("lease chat job: %w", err)
	}

	job := chat.Job{
		ID:             messageID,
		ConversationID: conversationID,
		Kind:           kind,
		Audio:          audio,
	}
	if kind == chat.KindAgent {
		rows, queryErr := transaction.Query(ctx, `
			SELECT role, content
			FROM chat_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND (status = 'completed' OR id = $3)
			ORDER BY created_at DESC, id DESC
			LIMIT 20
		`, tenantID, conversationID, messageID)
		if queryErr != nil {
			return chat.Job{}, false, fmt.Errorf("load chat context: %w", queryErr)
		}
		for rows.Next() {
			var item chat.ContextMessage
			if scanErr := rows.Scan(&item.Role, &item.Content); scanErr != nil {
				rows.Close()
				return chat.Job{}, false, fmt.Errorf("scan chat context: %w", scanErr)
			}
			job.Messages = append(job.Messages, item)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return chat.Job{}, false, fmt.Errorf("iterate chat context: %w", rowsErr)
		}
		rows.Close()
		for left, right := 0, len(job.Messages)-1; left < right; left, right = left+1, right-1 {
			job.Messages[left], job.Messages[right] = job.Messages[right], job.Messages[left]
		}
	}
	if err := transaction.Commit(ctx); err != nil {
		return chat.Job{}, false, fmt.Errorf("commit chat job claim: %w", err)
	}
	return job, true, nil
}

func (s *Postgres) CompleteJob(ctx context.Context, tenantID, workerID, kind, messageID, output string) error {
	if !utf8.ValidString(output) || strings.ContainsRune(output, '\x00') ||
		strings.TrimSpace(output) == "" || utf8.RuneCountInString(output) > chat.MaxMessageCharacters {
		return fmt.Errorf("worker output must contain 1-%d valid characters", chat.MaxMessageCharacters)
	}
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin chat job completion: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	var conversationID, currentKind, status, currentWorker string
	err = transaction.QueryRow(ctx, `
		SELECT conversation_id, kind, status, COALESCE(worker_id, '')
		FROM chat_messages
		WHERE tenant_id = $1 AND id = $2 AND role = 'user'
		FOR UPDATE
	`, tenantID, messageID).Scan(&conversationID, &currentKind, &status, &currentWorker)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read leased chat job: %w", err)
	}
	if kind == chat.KindAgent && status == chat.StatusCompleted {
		return nil
	}
	if kind == chat.KindSpeech && status == chat.StatusPending && currentKind == chat.KindAgent {
		return nil
	}
	if currentKind != kind || status != chat.StatusLeased || currentWorker != workerID {
		return chat.ErrJobConflict
	}

	if kind == chat.KindSpeech {
		_, err = transaction.Exec(ctx, `
			UPDATE chat_messages
			SET content = $3, kind = 'agent', status = 'pending',
			    audio_data = NULL, audio_expires_at = NULL, worker_id = NULL,
			    lease_until = NULL, attempt_count = 0, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, messageID, strings.TrimSpace(output))
		if err != nil {
			return fmt.Errorf("save speech transcription: %w", err)
		}
	} else if kind == chat.KindAgent {
		assistantID, idErr := ident.NewUUID()
		if idErr != nil {
			return idErr
		}
		_, err = transaction.Exec(ctx, `
			INSERT INTO chat_messages (id, tenant_id, conversation_id, role, content, status)
			VALUES ($1, $2, $3, 'assistant', $4, 'completed')
		`, assistantID, tenantID, conversationID, strings.TrimSpace(output))
		if err != nil {
			return fmt.Errorf("save assistant response: %w", err)
		}
		_, err = transaction.Exec(ctx, `
			UPDATE chat_messages
			SET status = 'completed', worker_id = NULL, lease_until = NULL, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, messageID)
		if err != nil {
			return fmt.Errorf("complete chat message: %w", err)
		}
	} else {
		return fmt.Errorf("unsupported chat job kind %q", kind)
	}
	if _, err := transaction.Exec(ctx, `
		UPDATE chat_conversations SET updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, conversationID); err != nil {
		return fmt.Errorf("update completed chat conversation: %w", err)
	}
	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit chat job completion: %w", err)
	}
	return nil
}

func (s *Postgres) FailJob(ctx context.Context, tenantID, workerID, kind, messageID string) error {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin chat job failure: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	var status, currentKind, currentWorker string
	var attempts int
	err = transaction.QueryRow(ctx, `
		SELECT status, kind, COALESCE(worker_id, ''), attempt_count
		FROM chat_messages
		WHERE tenant_id = $1 AND id = $2 AND role = 'user'
		FOR UPDATE
	`, tenantID, messageID).Scan(&status, &currentKind, &currentWorker, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read failed chat job: %w", err)
	}
	if status == chat.StatusCompleted || (kind == chat.KindSpeech && status == chat.StatusPending && currentKind == chat.KindAgent) {
		return nil
	}
	if currentKind != kind || status != chat.StatusLeased || currentWorker != workerID {
		return chat.ErrJobConflict
	}

	nextStatus := chat.StatusPending
	if attempts >= 3 {
		nextStatus = chat.StatusFailed
	}
	_, err = transaction.Exec(ctx, `
		UPDATE chat_messages
		SET status = $3,
		    audio_data = CASE WHEN $3 = 'failed' THEN NULL ELSE audio_data END,
		    audio_expires_at = CASE WHEN $3 = 'failed' THEN NULL ELSE audio_expires_at END,
		    worker_id = NULL, lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, messageID, nextStatus)
	if err != nil {
		return fmt.Errorf("record failed chat job: %w", err)
	}
	if _, err := transaction.Exec(ctx, `
		UPDATE chat_conversations SET updated_at = now()
		WHERE tenant_id = $1 AND id = (SELECT conversation_id FROM chat_messages WHERE tenant_id = $1 AND id = $2)
	`, tenantID, messageID); err != nil {
		return fmt.Errorf("update failed chat conversation: %w", err)
	}
	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit failed chat job: %w", err)
	}
	return nil
}

type chatRowScanner interface {
	Scan(...any) error
}

func scanConversation(row chatRowScanner) (chat.Conversation, error) {
	var result chat.Conversation
	err := row.Scan(&result.ID, &result.Title, &result.CreatedAt, &result.UpdatedAt)
	return result, err
}

func scanMessage(row chatRowScanner) (chat.Message, error) {
	var result chat.Message
	err := row.Scan(
		&result.ID,
		&result.ConversationID,
		&result.Role,
		&result.Content,
		&result.Status,
		&result.CreatedAt,
		&result.UpdatedAt,
	)
	return result, err
}

func readIdempotentMessage(ctx context.Context, transaction pgx.Tx, tenantID, idempotencyKey string) (chat.Conversation, chat.Message, []byte, error) {
	var conversation chat.Conversation
	var message chat.Message
	var hash []byte
	err := transaction.QueryRow(ctx, `
		SELECT c.id, c.title, c.created_at, c.updated_at,
		       m.id, m.conversation_id, m.role, m.content, m.status, m.created_at, m.updated_at, m.request_hash
		FROM chat_messages AS m
		JOIN chat_conversations AS c ON c.tenant_id = m.tenant_id AND c.id = m.conversation_id
		WHERE m.tenant_id = $1 AND m.idempotency_key = $2
	`, tenantID, idempotencyKey).Scan(
		&conversation.ID,
		&conversation.Title,
		&conversation.CreatedAt,
		&conversation.UpdatedAt,
		&message.ID,
		&message.ConversationID,
		&message.Role,
		&message.Content,
		&message.Status,
		&message.CreatedAt,
		&message.UpdatedAt,
		&hash,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return chat.Conversation{}, chat.Message{}, nil, err
		}
		return chat.Conversation{}, chat.Message{}, nil, fmt.Errorf("read idempotent chat message: %w", err)
	}
	return conversation, message, hash, nil
}

func (s *Postgres) readIdempotentReplay(ctx context.Context, tenantID, idempotencyKey string, requestHash [32]byte) (chat.Conversation, chat.Message, bool, error) {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("begin idempotent chat replay: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()
	conversation, message, existingHash, err := readIdempotentMessage(ctx, transaction, tenantID, idempotencyKey)
	if err != nil {
		return chat.Conversation{}, chat.Message{}, false, err
	}
	if !bytes.Equal(existingHash, requestHash[:]) {
		return chat.Conversation{}, chat.Message{}, false, chat.ErrIdempotencyConflict
	}
	if err := transaction.Commit(ctx); err != nil {
		return chat.Conversation{}, chat.Message{}, false, fmt.Errorf("commit idempotent chat replay: %w", err)
	}
	return conversation, message, true, nil
}

func conversationTitle(input chat.CreateInput) string {
	title := strings.TrimSpace(input.Content)
	if title == "" {
		title = "Voice message"
	}
	if utf8.RuneCountInString(title) > 80 {
		title = string([]rune(title)[:80])
	}
	return title
}
