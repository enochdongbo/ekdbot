package task

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound            = errors.New("task not found")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different content")
	ErrInvalidCursor       = errors.New("invalid pagination cursor")
)

const StatusPending = "pending"

type Task struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type Cursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

type Repository interface {
	Ping(context.Context) error
	Create(context.Context, string, string, string, string, CreateInput, [32]byte) (Task, bool, error)
	Get(context.Context, string, string) (Task, error)
	List(context.Context, string, *Cursor, int) ([]Task, error)
}
