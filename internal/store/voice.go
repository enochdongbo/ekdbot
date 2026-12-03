package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
)

const voiceSessionColumns = `
	id, conversation_id, status, transcript, last_sequence,
	message_id, created_at, updated_at
`

func (s *Postgres) StartVoiceSession(
	ctx context.Context,
	tenantID, actorID, conversationID, requestID, idempotencyKey string,
	requestHash [32]byte,
) (chat.VoiceSession, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("begin voice session: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(0, hashtext($1))`, tenantID); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("lock voice sessions: %w", err)
	}
	if err := expireVoiceSessionsTx(ctx, tx, tenantID); err != nil {
		return chat.VoiceSession{}, false, err
	}

	session, existingHash, err := readVoiceSessionByIdempotency(ctx, tx, tenantID, idempotencyKey)
	if err == nil {
		if !bytes.Equal(existingHash, requestHash[:]) {
			return chat.VoiceSession{}, false, chat.ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return chat.VoiceSession{}, false, fmt.Errorf("commit voice session replay: %w", err)
		}
		return session, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return chat.VoiceSession{}, false, err
	}

	var speechOnline bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM chat_worker_presence
			WHERE tenant_id = $1 AND kind = 'speech'
			  AND last_seen_at > now() - interval '45 seconds'
		)
	`, tenantID).Scan(&speechOnline); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("check speech worker status: %w", err)
	}
	if !speechOnline {
		return chat.VoiceSession{}, false, chat.ErrVoiceWorkerOffline
	}

	var activeSessions int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND actor_id = $2
		  AND status IN ('recording', 'finalizing')
	`, tenantID, actorID).Scan(&activeSessions); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("count active voice sessions: %w", err)
	}
	if activeSessions >= 2 {
		return chat.VoiceSession{}, false, chat.ErrVoiceQueueFull
	}

	if conversationID != "" {
		if _, err := scanConversation(tx.QueryRow(ctx, `
			SELECT id, title, created_at, updated_at
			FROM chat_conversations WHERE tenant_id = $1 AND id = $2
		`, tenantID, conversationID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return chat.VoiceSession{}, false, chat.ErrNotFound
			}
			return chat.VoiceSession{}, false, fmt.Errorf("get voice conversation: %w", err)
		}
	} else {
		conversationID, err = ident.NewUUID()
		if err != nil {
			return chat.VoiceSession{}, false, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO chat_conversations (id, tenant_id, actor_id, title)
			VALUES ($1, $2, $3, 'Voice conversation')
		`, conversationID, tenantID, actorID); err != nil {
			return chat.VoiceSession{}, false, fmt.Errorf("create voice conversation: %w", err)
		}
	}

	sessionID, err := ident.NewUUID()
	if err != nil {
		return chat.VoiceSession{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO chat_voice_sessions (
			id, tenant_id, actor_id, conversation_id, status, request_id,
			idempotency_key, request_hash
		) VALUES ($1, $2, $3, $4, 'recording', $5, $6, $7)
	`, sessionID, tenantID, actorID, conversationID, requestID, idempotencyKey, requestHash[:]); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("insert voice session: %w", err)
	}
	session, err = scanVoiceSession(tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`
		FROM chat_voice_sessions WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID))
	if err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("read created voice session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("commit voice session: %w", err)
	}
	return session, false, nil
}

func (s *Postgres) AppendVoiceChunk(
	ctx context.Context,
	tenantID, actorID, sessionID string,
	sequence int,
	audio []byte,
	requestHash [32]byte,
) (chat.VoiceSession, bool, error) {
	if sequence < 0 || sequence >= 360 || len(audio) == 0 || len(audio) > chat.MaxVoiceChunkBytes ||
		sha256.Sum256(audio) != requestHash {
		return chat.VoiceSession{}, false, chat.ErrInvalidVoiceRequest
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("begin voice chunk: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := expireVoiceSessionsTx(ctx, tx, tenantID); err != nil {
		return chat.VoiceSession{}, false, err
	}

	var status string
	var lastSequence int
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT status, last_sequence, created_at
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND actor_id = $2 AND id = $3
		FOR UPDATE
	`, tenantID, actorID, sessionID).Scan(&status, &lastSequence, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.VoiceSession{}, false, chat.ErrNotFound
	}
	if err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("lock voice session: %w", err)
	}
	if status != chat.VoiceStatusRecording {
		return chat.VoiceSession{}, false, chat.ErrVoiceSessionConflict
	}
	if time.Since(createdAt) > chat.MaxVoiceSessionDuration {
		if err := failVoiceSessionTx(ctx, tx, tenantID, sessionID); err != nil {
			return chat.VoiceSession{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return chat.VoiceSession{}, false, fmt.Errorf("expire voice session: %w", err)
		}
		return chat.VoiceSession{}, false, chat.ErrVoiceSessionConflict
	}
	if sequence <= lastSequence {
		var existingHash []byte
		err := tx.QueryRow(ctx, `
			SELECT request_hash FROM chat_voice_chunks
			WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
		`, tenantID, sessionID, sequence).Scan(&existingHash)
		if err == nil && bytes.Equal(existingHash, requestHash[:]) {
			session, readErr := scanVoiceSession(tx.QueryRow(ctx, `
				SELECT `+voiceSessionColumns+`
				FROM chat_voice_sessions WHERE tenant_id = $1 AND id = $2
			`, tenantID, sessionID))
			if readErr != nil {
				return chat.VoiceSession{}, false, fmt.Errorf("read replayed voice session: %w", readErr)
			}
			if err := tx.Commit(ctx); err != nil {
				return chat.VoiceSession{}, false, fmt.Errorf("commit voice chunk replay: %w", err)
			}
			return session, true, nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return chat.VoiceSession{}, false, fmt.Errorf("read existing voice chunk: %w", err)
		}
		return chat.VoiceSession{}, false, chat.ErrIdempotencyConflict
	}
	if sequence != lastSequence+1 {
		return chat.VoiceSession{}, false, chat.ErrInvalidVoiceRequest
	}

	var speechOnline bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM chat_worker_presence
			WHERE tenant_id = $1 AND kind = 'speech'
			  AND last_seen_at > now() - interval '45 seconds'
		)
	`, tenantID).Scan(&speechOnline); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("check speech worker status: %w", err)
	}
	if !speechOnline {
		return chat.VoiceSession{}, false, chat.ErrVoiceWorkerOffline
	}
	var queued int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM chat_voice_chunks
		WHERE tenant_id = $1 AND status IN ('pending', 'leased')
	`, tenantID).Scan(&queued); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("count queued voice chunks: %w", err)
	}
	if queued >= chat.MaxPendingVoiceChunks {
		return chat.VoiceSession{}, false, chat.ErrVoiceQueueFull
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO chat_voice_chunks (
			tenant_id, session_id, sequence, audio_data, request_hash, status
		) VALUES ($1, $2, $3, $4, $5, 'pending')
	`, tenantID, sessionID, sequence, audio, requestHash[:]); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("insert voice chunk: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET last_sequence = $3, expires_at = now() + interval '24 hours', updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID, sequence); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("update voice session sequence: %w", err)
	}
	session, err := scanVoiceSession(tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`
		FROM chat_voice_sessions WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID))
	if err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("read updated voice session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.VoiceSession{}, false, fmt.Errorf("commit voice chunk: %w", err)
	}
	return session, false, nil
}

func (s *Postgres) GetVoiceSession(ctx context.Context, tenantID, actorID, sessionID string) (chat.VoiceSession, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.VoiceSession{}, fmt.Errorf("begin voice session read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := expireVoiceSessionsTx(ctx, tx, tenantID); err != nil {
		return chat.VoiceSession{}, err
	}
	session, err := scanVoiceSession(tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND actor_id = $2 AND id = $3
	`, tenantID, actorID, sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.VoiceSession{}, chat.ErrNotFound
	}
	if err != nil {
		return chat.VoiceSession{}, fmt.Errorf("read voice session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.VoiceSession{}, fmt.Errorf("commit voice session read: %w", err)
	}
	return session, nil
}

func (s *Postgres) FinishVoiceSession(
	ctx context.Context,
	tenantID, actorID, sessionID string,
	finalSequence int,
	requestID string,
) (chat.VoiceSession, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.VoiceSession{}, fmt.Errorf("begin finish voice session: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := expireVoiceSessionsTx(ctx, tx, tenantID); err != nil {
		return chat.VoiceSession{}, err
	}

	session, err := scanVoiceSession(tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND actor_id = $2 AND id = $3
		FOR UPDATE
	`, tenantID, actorID, sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.VoiceSession{}, chat.ErrNotFound
	}
	if err != nil {
		return chat.VoiceSession{}, fmt.Errorf("lock voice session for finish: %w", err)
	}
	if session.Status == chat.VoiceStatusCompleted && session.LastSequence == finalSequence {
		if err := tx.Commit(ctx); err != nil {
			return chat.VoiceSession{}, fmt.Errorf("commit completed voice session replay: %w", err)
		}
		return session, nil
	}
	if session.Status == chat.VoiceStatusFinalizing {
		var existingFinalSequence int
		if err := tx.QueryRow(ctx, `
			SELECT final_sequence FROM chat_voice_sessions
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, sessionID).Scan(&existingFinalSequence); err != nil {
			return chat.VoiceSession{}, fmt.Errorf("read final voice sequence: %w", err)
		}
		if existingFinalSequence != finalSequence {
			return chat.VoiceSession{}, chat.ErrVoiceSessionConflict
		}
	} else if session.Status != chat.VoiceStatusRecording {
		return chat.VoiceSession{}, chat.ErrVoiceSessionConflict
	}
	if finalSequence < 0 || finalSequence != session.LastSequence {
		return chat.VoiceSession{}, chat.ErrInvalidVoiceRequest
	}
	if session.Status == chat.VoiceStatusRecording {
		if _, err := tx.Exec(ctx, `
			UPDATE chat_voice_sessions
			SET status = 'finalizing', final_sequence = $3,
			    finish_request_id = $4, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, sessionID, finalSequence, requestID); err != nil {
			return chat.VoiceSession{}, fmt.Errorf("mark voice session finalizing: %w", err)
		}
	}
	if err := finalizeVoiceSessionTx(ctx, tx, tenantID, sessionID); err != nil {
		return chat.VoiceSession{}, err
	}
	session, err = scanVoiceSession(tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`
		FROM chat_voice_sessions WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID))
	if err != nil {
		return chat.VoiceSession{}, fmt.Errorf("read finalized voice session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.VoiceSession{}, fmt.Errorf("commit finish voice session: %w", err)
	}
	return session, nil
}

func (s *Postgres) CancelVoiceSession(ctx context.Context, tenantID, actorID, sessionID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin cancel voice session: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	err = tx.QueryRow(ctx, `
		SELECT status FROM chat_voice_sessions
		WHERE tenant_id = $1 AND actor_id = $2 AND id = $3
		FOR UPDATE
	`, tenantID, actorID, sessionID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock voice session for cancel: %w", err)
	}
	if status == chat.VoiceStatusCancelled {
		return tx.Commit(ctx)
	}
	if status != chat.VoiceStatusRecording && status != chat.VoiceStatusFinalizing {
		return chat.ErrVoiceSessionConflict
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks
		SET status = 'failed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND session_id = $2
		  AND status IN ('pending', 'leased')
	`, tenantID, sessionID); err != nil {
		return fmt.Errorf("clear cancelled voice chunks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET status = 'cancelled', final_sequence = NULL,
		    finish_request_id = NULL, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID); err != nil {
		return fmt.Errorf("cancel voice session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit voice session cancellation: %w", err)
	}
	return nil
}

func (s *Postgres) ClaimVoiceChunk(ctx context.Context, tenantID, workerID string, lease time.Duration) (chat.VoiceChunk, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("begin voice chunk claim: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := expireVoiceSessionsTx(ctx, tx, tenantID); err != nil {
		return chat.VoiceChunk{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks
		SET status = 'failed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND status = 'leased'
		  AND lease_until <= now() AND attempt_count >= 3
	`, tenantID); err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("fail exhausted voice leases: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions s
		SET status = 'failed', updated_at = now()
		WHERE s.tenant_id = $1 AND s.status IN ('recording', 'finalizing')
		  AND EXISTS (
			SELECT 1 FROM chat_voice_chunks c
			WHERE c.tenant_id = s.tenant_id AND c.session_id = s.id
			  AND c.status = 'failed'
		  )
	`, tenantID); err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("fail exhausted voice sessions: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks c
		SET status = 'failed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		FROM chat_voice_sessions s
		WHERE c.tenant_id = $1 AND c.tenant_id = s.tenant_id
		  AND c.session_id = s.id AND s.status = 'failed'
		  AND c.status IN ('pending', 'leased')
	`, tenantID); err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("clear failed voice sessions: %w", err)
	}

	var chunk chat.VoiceChunk
	err = tx.QueryRow(ctx, `
		SELECT c.session_id, c.sequence, c.audio_data
		FROM chat_voice_chunks c
		JOIN chat_voice_sessions s
		  ON s.tenant_id = c.tenant_id AND s.id = c.session_id
		WHERE c.tenant_id = $1
		  AND s.status IN ('recording', 'finalizing')
		  AND (c.status = 'pending' OR (c.status = 'leased' AND c.lease_until <= now()))
		  AND NOT EXISTS (
			SELECT 1 FROM chat_voice_chunks earlier
			WHERE earlier.tenant_id = c.tenant_id AND earlier.session_id = c.session_id
			  AND earlier.sequence < c.sequence AND earlier.status <> 'completed'
		  )
		ORDER BY c.created_at, c.session_id, c.sequence
		FOR UPDATE OF c SKIP LOCKED
		LIMIT 1
	`, tenantID).Scan(&chunk.SessionID, &chunk.Sequence, &chunk.Audio)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return chat.VoiceChunk{}, false, fmt.Errorf("commit empty voice claim: %w", err)
		}
		return chat.VoiceChunk{}, false, nil
	}
	if err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("select voice chunk: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks
		SET status = 'leased', worker_id = $4,
		    lease_until = now() + ($5::double precision * interval '1 second'),
		    attempt_count = attempt_count + 1, updated_at = now()
		WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
	`, tenantID, chunk.SessionID, chunk.Sequence, workerID, lease.Seconds()); err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("lease voice chunk: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return chat.VoiceChunk{}, false, fmt.Errorf("commit voice chunk claim: %w", err)
	}
	return chunk, true, nil
}

func (s *Postgres) CompleteVoiceChunk(ctx context.Context, tenantID, workerID, sessionID string, sequence int, transcript string) error {
	if !utf8.ValidString(transcript) || strings.ContainsRune(transcript, '\x00') ||
		utf8.RuneCountInString(transcript) > chat.MaxVoiceChunkTextChars {
		return chat.ErrInvalidVoiceRequest
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin voice chunk completion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var chunkStatus string
	var leasedWorker *string
	err = tx.QueryRow(ctx, `
		SELECT status, worker_id FROM chat_voice_chunks
		WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
		FOR UPDATE
	`, tenantID, sessionID, sequence).Scan(&chunkStatus, &leasedWorker)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock voice chunk for completion: %w", err)
	}
	if chunkStatus == "completed" {
		return tx.Commit(ctx)
	}
	if chunkStatus != "leased" || leasedWorker == nil || *leasedWorker != workerID {
		return chat.ErrJobConflict
	}

	var status, currentTranscript string
	var finalSequence *int
	err = tx.QueryRow(ctx, `
		SELECT status, transcript, final_sequence
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND id = $2
		FOR UPDATE
	`, tenantID, sessionID).Scan(&status, &currentTranscript, &finalSequence)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock voice session for completion: %w", err)
	}
	if status != chat.VoiceStatusRecording && status != chat.VoiceStatusFinalizing {
		return chat.ErrVoiceSessionConflict
	}
	var earlierIncomplete int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM chat_voice_chunks
		WHERE tenant_id = $1 AND session_id = $2
		  AND sequence < $3 AND status <> 'completed'
	`, tenantID, sessionID, sequence).Scan(&earlierIncomplete); err != nil {
		return fmt.Errorf("verify voice chunk order: %w", err)
	}
	if earlierIncomplete != 0 {
		return chat.ErrVoiceSessionConflict
	}
	transcript = strings.TrimSpace(transcript)
	updatedTranscript := strings.TrimSpace(strings.TrimSpace(currentTranscript) + " " + transcript)
	if utf8.RuneCountInString(updatedTranscript) > chat.MaxVoiceTranscriptChars {
		if err := failVoiceSessionTx(ctx, tx, tenantID, sessionID); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit oversized voice transcript failure: %w", err)
		}
		return chat.ErrVoiceTranscriptTooLong
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks
		SET status = 'completed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
	`, tenantID, sessionID, sequence); err != nil {
		return fmt.Errorf("complete voice chunk: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET transcript = $3, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID, updatedTranscript); err != nil {
		return fmt.Errorf("append voice transcript: %w", err)
	}
	if status == chat.VoiceStatusFinalizing && finalSequence != nil && sequence == *finalSequence {
		if err := finalizeVoiceSessionTx(ctx, tx, tenantID, sessionID); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit voice chunk completion: %w", err)
	}
	return nil
}

func (s *Postgres) FailVoiceChunk(ctx context.Context, tenantID, workerID, sessionID string, sequence int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin voice chunk failure: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status, leasedWorker string
	var attempts int
	err = tx.QueryRow(ctx, `
		SELECT status, COALESCE(worker_id, ''), attempt_count
		FROM chat_voice_chunks
		WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
		FOR UPDATE
	`, tenantID, sessionID, sequence).Scan(&status, &leasedWorker, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock failed voice chunk: %w", err)
	}
	if status == "completed" {
		return tx.Commit(ctx)
	}
	if status != "leased" || leasedWorker != workerID {
		return chat.ErrJobConflict
	}
	if attempts < 3 {
		if _, err := tx.Exec(ctx, `
			UPDATE chat_voice_chunks
			SET status = 'pending', worker_id = NULL, lease_until = NULL, updated_at = now()
			WHERE tenant_id = $1 AND session_id = $2 AND sequence = $3
		`, tenantID, sessionID, sequence); err != nil {
			return fmt.Errorf("release voice chunk for retry: %w", err)
		}
	} else if err := failVoiceSessionTx(ctx, tx, tenantID, sessionID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit voice chunk failure: %w", err)
	}
	return nil
}

func (s *Postgres) HeartbeatWorker(ctx context.Context, tenantID, kind, workerID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO chat_worker_presence (tenant_id, kind, worker_id, last_seen_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (tenant_id, kind, worker_id)
		DO UPDATE SET last_seen_at = now()
	`, tenantID, kind, workerID)
	if err != nil {
		return fmt.Errorf("update worker heartbeat: %w", err)
	}
	return nil
}

func (s *Postgres) ListWorkerStatus(ctx context.Context, tenantID string) (chat.WorkerStatus, error) {
	var status chat.WorkerStatus
	err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(bool_or(kind = 'agent' AND last_seen_at > now() - interval '45 seconds'), false),
			COALESCE(bool_or(kind = 'speech' AND last_seen_at > now() - interval '45 seconds'), false)
		FROM chat_worker_presence WHERE tenant_id = $1
	`, tenantID).Scan(&status.AgentOnline, &status.SpeechOnline)
	if err != nil {
		return chat.WorkerStatus{}, fmt.Errorf("read worker status: %w", err)
	}
	return status, nil
}

func scanVoiceSession(row interface{ Scan(...any) error }) (chat.VoiceSession, error) {
	var session chat.VoiceSession
	var messageID *string
	err := row.Scan(
		&session.ID, &session.ConversationID, &session.Status, &session.Transcript,
		&session.LastSequence, &messageID, &session.CreatedAt, &session.UpdatedAt,
	)
	if messageID != nil {
		session.MessageID = *messageID
	}
	return session, err
}

func readVoiceSessionByIdempotency(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, idempotencyKey string,
) (chat.VoiceSession, []byte, error) {
	var session chat.VoiceSession
	var messageID *string
	var requestHash []byte
	err := tx.QueryRow(ctx, `
		SELECT `+voiceSessionColumns+`, request_hash
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND idempotency_key = $2
	`, tenantID, idempotencyKey).Scan(
		&session.ID, &session.ConversationID, &session.Status, &session.Transcript,
		&session.LastSequence, &messageID, &session.CreatedAt, &session.UpdatedAt,
		&requestHash,
	)
	if messageID != nil {
		session.MessageID = *messageID
	}
	return session, requestHash, err
}

func expireVoiceSessionsTx(ctx context.Context, tx pgx.Tx, tenantID string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks c
		SET status = 'failed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		FROM chat_voice_sessions s
		WHERE c.tenant_id = $1 AND c.tenant_id = s.tenant_id AND c.session_id = s.id
		  AND s.status IN ('recording', 'finalizing') AND s.expires_at <= now()
		  AND c.status IN ('pending', 'leased')
	`, tenantID); err != nil {
		return fmt.Errorf("clear expired voice chunks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET status = 'failed', updated_at = now()
		WHERE tenant_id = $1 AND status IN ('recording', 'finalizing')
		  AND expires_at <= now()
	`, tenantID); err != nil {
		return fmt.Errorf("expire voice sessions: %w", err)
	}
	return nil
}

func failVoiceSessionTx(ctx context.Context, tx pgx.Tx, tenantID, sessionID string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_chunks
		SET status = 'failed', audio_data = NULL, worker_id = NULL,
		    lease_until = NULL, updated_at = now()
		WHERE tenant_id = $1 AND session_id = $2
		  AND status IN ('pending', 'leased')
	`, tenantID, sessionID); err != nil {
		return fmt.Errorf("clear failed voice chunks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET status = 'failed', updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID); err != nil {
		return fmt.Errorf("fail voice session: %w", err)
	}
	return nil
}

func finalizeVoiceSessionTx(ctx context.Context, tx pgx.Tx, tenantID, sessionID string) error {
	var status, conversationID, transcript, requestID string
	var finishRequestID *string
	var finalSequence *int
	err := tx.QueryRow(ctx, `
		SELECT status, conversation_id, transcript, request_id, finish_request_id, final_sequence
		FROM chat_voice_sessions
		WHERE tenant_id = $1 AND id = $2
		FOR UPDATE
	`, tenantID, sessionID).Scan(
		&status, &conversationID, &transcript, &requestID, &finishRequestID, &finalSequence,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read voice session for finalization: %w", err)
	}
	if status != chat.VoiceStatusFinalizing || finalSequence == nil {
		return chat.ErrVoiceSessionConflict
	}
	var incomplete int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM chat_voice_chunks
		WHERE tenant_id = $1 AND session_id = $2
		  AND (sequence > $3 OR status <> 'completed')
	`, tenantID, sessionID, *finalSequence).Scan(&incomplete); err != nil {
		return fmt.Errorf("check voice chunks before finalization: %w", err)
	}
	if incomplete > 0 {
		return nil
	}
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		_, err := tx.Exec(ctx, `
			UPDATE chat_voice_sessions
			SET status = 'completed', message_id = NULL, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, sessionID)
		if err != nil {
			return fmt.Errorf("complete empty voice session: %w", err)
		}
		return nil
	}
	if utf8.RuneCountInString(transcript) > chat.MaxVoiceTranscriptChars {
		return chat.ErrVoiceTranscriptTooLong
	}
	messageID, err := ident.NewUUID()
	if err != nil {
		return err
	}
	idempotencyKey := "voice:" + sessionID
	requestHash := sha256.Sum256([]byte("voice-transcript:" + transcript))
	messageRequestID := requestID
	if finishRequestID != nil {
		messageRequestID = *finishRequestID
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO chat_messages (
			id, tenant_id, conversation_id, role, content, status, kind,
			request_id, idempotency_key, request_hash
		) VALUES ($1, $2, $3, 'user', $4, 'pending', 'agent', $5, $6, $7)
		ON CONFLICT (tenant_id, idempotency_key) DO NOTHING
		RETURNING id
	`, messageID, tenantID, conversationID, transcript, messageRequestID, idempotencyKey, requestHash[:]).Scan(&messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		var existingHash []byte
		if err := tx.QueryRow(ctx, `
			SELECT id, request_hash FROM chat_messages
			WHERE tenant_id = $1 AND idempotency_key = $2
		`, tenantID, idempotencyKey).Scan(&messageID, &existingHash); err != nil {
			return fmt.Errorf("read finalized voice message: %w", err)
		}
		if !bytes.Equal(existingHash, requestHash[:]) {
			return chat.ErrIdempotencyConflict
		}
	} else if err != nil {
		return fmt.Errorf("insert finalized voice message: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_conversations SET updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, conversationID); err != nil {
		return fmt.Errorf("update voice conversation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chat_voice_sessions
		SET status = 'completed', message_id = $3, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, sessionID, messageID); err != nil {
		return fmt.Errorf("complete voice session: %w", err)
	}
	return nil
}
