package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"ekdbot/control-plane/internal/ident"
	"ekdbot/control-plane/internal/task"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

func (s *Postgres) Close() {
	s.pool.Close()
}

func (s *Postgres) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *Postgres) Create(
	ctx context.Context,
	tenantID string,
	actorID string,
	requestID string,
	idempotencyKey string,
	input task.CreateInput,
	requestHash [32]byte,
) (task.Task, bool, error) {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return task.Task{}, false, fmt.Errorf("begin task transaction: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	id, err := ident.NewUUID()
	if err != nil {
		return task.Task{}, false, err
	}
	created, err := scanTask(transaction.QueryRow(ctx, `
		INSERT INTO tasks (
			id, tenant_id, idempotency_key, request_hash, title, description, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, idempotency_key) DO NOTHING
		RETURNING id, title, description, status, created_at, updated_at
	`, id, tenantID, idempotencyKey, requestHash[:], input.Title, input.Description, task.StatusPending))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return task.Task{}, false, fmt.Errorf("insert task: %w", err)
	}
	if err == nil {
		eventID, idErr := ident.NewUUID()
		if idErr != nil {
			return task.Task{}, false, idErr
		}
		_, err = transaction.Exec(ctx, `
			INSERT INTO task_events (id, tenant_id, task_id, actor_id, request_id, event_type)
			VALUES ($1, $2, $3, $4, $5, 'task.created')
		`, eventID, tenantID, created.ID, actorID, requestID)
		if err != nil {
			return task.Task{}, false, fmt.Errorf("record task event: %w", err)
		}
		if err := transaction.Commit(ctx); err != nil {
			return task.Task{}, false, fmt.Errorf("commit task transaction: %w", err)
		}
		return created, false, nil
	}

	var existing task.Task
	var existingHash []byte
	err = transaction.QueryRow(ctx, `
		SELECT id, title, description, status, created_at, updated_at, request_hash
		FROM tasks
		WHERE tenant_id = $1 AND idempotency_key = $2
	`, tenantID, idempotencyKey).Scan(
		&existing.ID,
		&existing.Title,
		&existing.Description,
		&existing.Status,
		&existing.CreatedAt,
		&existing.UpdatedAt,
		&existingHash,
	)
	if err != nil {
		return task.Task{}, false, fmt.Errorf("read idempotent task: %w", err)
	}
	if !bytes.Equal(existingHash, requestHash[:]) {
		return task.Task{}, false, task.ErrIdempotencyConflict
	}
	if err := transaction.Commit(ctx); err != nil {
		return task.Task{}, false, fmt.Errorf("commit idempotent replay: %w", err)
	}
	return existing, true, nil
}

func (s *Postgres) Get(ctx context.Context, tenantID, id string) (task.Task, error) {
	result, err := scanTask(s.pool.QueryRow(ctx, `
		SELECT id, title, description, status, created_at, updated_at
		FROM tasks
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return task.Task{}, task.ErrNotFound
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("get task: %w", err)
	}
	return result, nil
}

func (s *Postgres) List(ctx context.Context, tenantID string, cursor *task.Cursor, limit int) ([]task.Task, error) {
	var rows pgx.Rows
	var err error
	if cursor == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id, title, description, status, created_at, updated_at
			FROM tasks
			WHERE tenant_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		`, tenantID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, title, description, status, created_at, updated_at
			FROM tasks
			WHERE tenant_id = $1
			  AND (created_at < $2 OR (created_at = $2 AND id < $3))
			ORDER BY created_at DESC, id DESC
			LIMIT $4
		`, tenantID, cursor.CreatedAt, cursor.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	results := make([]task.Task, 0, limit)
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan task: %w", scanErr)
		}
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return results, nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanTask(row rowScanner) (task.Task, error) {
	var result task.Task
	err := row.Scan(
		&result.ID,
		&result.Title,
		&result.Description,
		&result.Status,
		&result.CreatedAt,
		&result.UpdatedAt,
	)
	return result, err
}
